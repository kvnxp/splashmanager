package routerd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestStatusRecorder(t *testing.T) {
	sr := &statusRecorder{ResponseWriter: httptest.NewRecorder(), capture: true, maxBody: 4}
	// the implicit 200 of the first Write must be recorded
	if _, err := sr.Write([]byte("abcdefgh")); err != nil {
		t.Fatal(err)
	}
	if sr.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", sr.status)
	}
	if sr.bytes != 8 {
		t.Fatalf("bytes = %d, want 8", sr.bytes)
	}
	if string(sr.buf) != "abcd" {
		t.Fatalf("buf = %q, want the capped prefix", sr.buf)
	}
	// an explicit WriteHeader wins, later ones are ignored
	sr2 := &statusRecorder{ResponseWriter: httptest.NewRecorder()}
	sr2.WriteHeader(http.StatusTeapot)
	sr2.WriteHeader(http.StatusOK)
	if sr2.status != http.StatusTeapot {
		t.Fatalf("status = %d, want 418", sr2.status)
	}
}

type flushTester struct {
	http.ResponseWriter
	flushed *bool
}

func (f *flushTester) Flush() { *f.flushed = true }

func TestStatusRecorderFlushUnwrap(t *testing.T) {
	// SSE streaming depends on Flush surviving the wrapper
	flushed := false
	fw := &flushTester{flushed: &flushed}
	sr := &statusRecorder{ResponseWriter: fw}
	sr.Flush()
	if !flushed {
		t.Fatal("Flush did not forward")
	}
	if sr.Unwrap() != http.ResponseWriter(fw) {
		t.Fatal("Unwrap did not return the wrapped writer")
	}
}

func TestRequestRing(t *testing.T) {
	r := &Router{}
	for range reqRingCap + 10 {
		r.addRequest(apiRecord{Path: "/v1/models"})
	}
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	if len(r.reqs) != reqRingCap {
		t.Fatalf("ring len = %d, want %d", len(r.reqs), reqRingCap)
	}
	if r.reqs[0].Seq != 11 {
		t.Fatalf("oldest seq = %d, want 11 (the ring dropped the first 10)", r.reqs[0].Seq)
	}
	if r.reqs[len(r.reqs)-1].Seq != int64(reqRingCap+10) {
		t.Fatalf("newest seq = %d", r.reqs[len(r.reqs)-1].Seq)
	}
}

func TestTruncateForLog(t *testing.T) {
	if got := truncateForLog(nil); got != "" {
		t.Fatalf("nil = %q", got)
	}
	if got := truncateForLog([]byte("hi")); got != "hi" {
		t.Fatalf("small = %q", got)
	}
	big := make([]byte, bodyCap+5)
	if got, want := truncateForLog(big), string(big[:bodyCap])+"…"; got != want {
		t.Fatalf("truncated = %d bytes, want %d", len(got), len(want))
	}
}

// fakeRPC points a Router at an httptest server standing in for the
// relay's RPC bridge.
func fakeRPC(t *testing.T, handler http.HandlerFunc) *Router {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	r := &Router{}
	r.mu.Lock()
	r.st.UIPort = port
	r.mu.Unlock()
	return r
}

func TestAwaitModelServedImmediately(t *testing.T) {
	r := fakeRPC(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"value":{"served":true,"retry":false,"reason":""}}`))
	})
	rec := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	reason, retry := r.awaitModel(rec, "m")
	if reason != "" || retry {
		t.Fatalf("reason = %q retry = %v, want served immediately", reason, retry)
	}
}

func TestAwaitModelWaitsThroughLoading(t *testing.T) {
	var calls int32
	r := fakeRPC(t, func(w http.ResponseWriter, _ *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			_, _ = w.Write([]byte(`{"ok":true,"value":{"served":false,"retry":true,"reason":"model loading"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"value":{"served":true,"retry":false,"reason":""}}`))
	})
	rec := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	start := time.Now()
	reason, retry := r.awaitModel(rec, "m")
	if reason != "" || retry {
		t.Fatalf("reason = %q retry = %v, want served after the load", reason, retry)
	}
	if n := atomic.LoadInt32(&calls); n != 3 {
		t.Fatalf("rpc calls = %d, want 3", n)
	}
	if d := time.Since(start); d < 2*time.Second {
		t.Fatalf("returned after %s, want at least the two 1 s waits", d)
	}
}

func TestAwaitModelFallsBackOnRPCFailure(t *testing.T) {
	// an old app answers unknown methods with a 400 error envelope — the
	// router must fall through to the engine instead of blocking
	r := fakeRPC(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"unknown method"}}`))
	})
	rec := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	start := time.Now()
	reason, retry := r.awaitModel(rec, "m")
	if reason != "" || retry {
		t.Fatalf("reason = %q retry = %v, want fall-through", reason, retry)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("blocked %s on an RPC failure", d)
	}
}

func TestRequestEffort(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"chat effort", `{"reasoning_effort":"high"}`, "high"},
		{"chat effort none", `{"reasoning_effort":"none"}`, ""},
		{"absent", `{"temperature":0.5}`, ""},
		{"responses effort", `{"reasoning":{"effort":"xhigh"}}`, "xhigh"},
		{"anthropic output_config", `{"output_config":{"effort":"low"}}`, "low"},
		{"anthropic thinking on", `{"thinking":{"type":"enabled","budget_tokens":4096}}`, "on"},
		{"anthropic thinking off", `{"thinking":{"type":"disabled"}}`, ""},
		{"kwargs effort wins", `{"reasoning_effort":"low","chat_template_kwargs":{"reasoning_effort":"max"}}`, "max"},
		{"kwargs disables", `{"reasoning_effort":"high","chat_template_kwargs":{"enable_thinking":false}}`, ""},
		{"kwargs enables", `{"chat_template_kwargs":{"enable_thinking":true}}`, "on"},
		{"case and space", `{"reasoning_effort":" High "}`, "high"},
		{"garbage effort", `{"reasoning_effort":"very high!"}`, ""},
	}
	for _, c := range cases {
		var obj map[string]any
		if err := json.Unmarshal([]byte(c.body), &obj); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := requestEffort(obj); got != c.want {
			t.Errorf("%s: effort = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBeginEndRequest(t *testing.T) {
	r := &Router{}
	seq := r.beginRequest(apiRecord{Path: "/v1/chat/completions", Effort: "high"})
	r.reqMu.Lock()
	if len(r.reqs) != 1 || r.reqs[0].Status != 0 || r.reqs[0].Effort != "high" {
		t.Fatalf("in-flight record = %+v", r.reqs)
	}
	r.reqMu.Unlock()
	r.endRequest(seq, http.StatusOK, 1234, 99, "ok")
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	rec := r.reqs[0]
	if rec.Status != http.StatusOK || rec.DurMS != 1234 || rec.ResBytes != 99 || rec.ResBody != "ok" || rec.Effort != "high" {
		t.Fatalf("ended record = %+v", rec)
	}
}
