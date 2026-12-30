package routerd

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"splashmanager/routerstate"
)

func TestStatusRecorder(t *testing.T) {
	sr := &statusRecorder{ResponseWriter: httptest.NewRecorder(), capture: true}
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
	// bodies are kept whole — no prefix truncation
	if string(sr.buf) != "abcdefgh" {
		t.Fatalf("buf = %q, want the whole body", sr.buf)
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

func TestStatusRecorderBodyCap(t *testing.T) {
	old := respBodyCap
	respBodyCap = 100
	defer func() { respBodyCap = old }()
	sr := &statusRecorder{ResponseWriter: httptest.NewRecorder(), capture: true}
	if _, err := sr.Write([]byte(strings.Repeat("x", respBodyCap+5))); err != nil {
		t.Fatal(err)
	}
	if !sr.truncated {
		t.Fatal("cap exceeded without the truncation flag")
	}
	if len(sr.buf) != respBodyCap || !strings.HasSuffix(string(sr.buf), truncMark) {
		t.Fatalf("buf = %q, want %d bytes ending with %q", sr.buf, respBodyCap, truncMark)
	}
}

func TestBodyBudgetEvictsOldest(t *testing.T) {
	old := bodyBudget
	bodyBudget = 300
	defer func() { bodyBudget = old }()
	r := &Router{}
	body := strings.Repeat("b", 100)
	for _, p := range []string{"/a", "/b", "/c", "/d"} {
		r.appendRequest(apiRecord{Path: p, ResBody: body})
	}
	// the 4th body did not fit: the oldest one gave its bytes up, the
	// newest always keeps its body
	r.reqMu.Lock()
	if r.bodyBytes != bodyBudget {
		t.Fatalf("bodyBytes = %d, want %d", r.bodyBytes, bodyBudget)
	}
	if r.reqs[0].ResBody != "" {
		t.Fatal("oldest body should have been evicted")
	}
	if r.reqs[3].ResBody != body {
		t.Fatal("newest body must stay")
	}
	r.reqMu.Unlock()
	// endRequest accounts the completed body the same way
	seq := r.beginRequest(apiRecord{Path: "/e"})
	r.endRequest(seq, 200, 1, int64(len(body)), body, "")
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	if r.bodyBytes != bodyBudget {
		t.Fatalf("bodyBytes after endRequest = %d, want %d", r.bodyBytes, bodyBudget)
	}
	if r.reqs[4].ResBody != body {
		t.Fatal("completed record must keep its body")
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
	r.endRequest(seq, http.StatusOK, 1234, 99, "ok", "Content-Type: text/plain")
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	rec := r.reqs[0]
	if rec.Status != http.StatusOK || rec.DurMS != 1234 || rec.ResBytes != 99 || rec.ResBody != "ok" || rec.ResHeaders != "Content-Type: text/plain" || rec.Effort != "high" {
		t.Fatalf("ended record = %+v", rec)
	}
}

// testRouter builds a Router serving its mux on an httptest server with the
// given state and registry DB, and returns the server URL plus a snapshot
// of the request ring.
func testRouter(t *testing.T, st routerstate.State, dbPath string) (string, func() []apiRecord) {
	t.Helper()
	r := &Router{dbPath: dbPath}
	r.mu.Lock()
	r.st = st
	r.mu.Unlock()
	ts := httptest.NewServer(r.recordAll(r.authed(r.mux())))
	t.Cleanup(ts.Close)
	return ts.URL, func() []apiRecord {
		r.reqMu.Lock()
		defer r.reqMu.Unlock()
		return append([]apiRecord(nil), r.reqs...)
	}
}

func TestAuthedRefusalRecorded(t *testing.T) {
	url, records := testRouter(t, routerstate.State{APIKey: "k"}, "")
	// a refused API call lands in the ring with its 401
	resp, err := http.Get(url + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	recs := records()
	if len(recs) != 1 || recs[0].Path != "/v1/models" || recs[0].Status != http.StatusUnauthorized {
		t.Fatalf("ring = %+v, want one 401 /v1/models record", recs)
	}
	// a refused /logs/* call is the log's own plumbing — not recorded
	resp2, err := http.Get(url + "/logs/requests")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if len(records()) != 1 {
		t.Fatalf("ring grew on a /logs/* refusal: %+v", records())
	}
}

func TestEngineUtilityPathRecorded(t *testing.T) {
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	t.Cleanup(engine.Close)
	url, records := testRouter(t, routerstate.State{APIKey: "k", EngineBase: engine.URL}, "")
	req, _ := http.NewRequest(http.MethodGet, url+"/status", nil)
	req.Header.Set("Authorization", "Bearer k")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	recs := records()
	if len(recs) != 1 {
		t.Fatalf("ring = %+v, want one record", recs)
	}
	rec := recs[0]
	if rec.Path != "/status" || rec.Status != http.StatusOK || rec.ResBytes != int64(len(`{"status":"ok"}`)) {
		t.Fatalf("record = %+v", rec)
	}
}

func TestNoEngineRefusalRecorded(t *testing.T) {
	url, records := testRouter(t, routerstate.State{APIKey: "k"}, "") // no EngineBase
	req, _ := http.NewRequest(http.MethodGet, url+"/status", nil)
	req.Header.Set("Authorization", "Bearer k")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	recs := records()
	if len(recs) != 1 || recs[0].Path != "/status" || recs[0].Status != http.StatusServiceUnavailable {
		t.Fatalf("ring = %+v, want one 503 /status record", recs)
	}
}

func TestAppModelsRecorded(t *testing.T) {
	// a temporary registry with one model for appModels to list
	dbPath := filepath.Join(t.TempDir(), "reg.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`create table models (id text primary key, family text, quant text, path text, served integer, format text)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`insert into models values ('m1', 'qwen', '4bit', '/tmp/m1', 1, 'mlx')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	url, records := testRouter(t, routerstate.State{APIKey: "k", CaptureBodies: true}, dbPath)
	req, _ := http.NewRequest(http.MethodGet, url+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer k")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "m1") {
		t.Fatalf("status = %d body = %s", resp.StatusCode, body)
	}
	recs := records()
	if len(recs) != 1 {
		t.Fatalf("ring = %+v, want one record", recs)
	}
	rec := recs[0]
	if rec.Path != "/v1/models" || rec.Status != http.StatusOK || rec.ResBody == "" {
		t.Fatalf("record = %+v (body capture on must keep the response)", rec)
	}
}

func TestWebAndBridgePathsRecorded(t *testing.T) {
	// every path is recorded now, not just the API surface: web UI paths
	// and the RPC bridge land in the ring (here the relay is down, so they
	// answer 503 — the record still lands with method and path)
	url, records := testRouter(t, routerstate.State{APIKey: "k"}, "")
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/assets/app.js"},
		{http.MethodPost, "/rpc"},
		{http.MethodGet, "/ready"},
	} {
		req, _ := http.NewRequest(tc.method, url+tc.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	recs := records()
	if len(recs) != 4 {
		t.Fatalf("ring = %+v, want four records (/, /assets/app.js, /rpc, /ready)", recs)
	}
	seen := map[string]bool{}
	for _, rec := range recs {
		seen[rec.Method+" "+rec.Path] = true
	}
	for _, want := range []string{"GET /", "GET /assets/app.js", "POST /rpc", "GET /ready"} {
		if !seen[want] {
			t.Fatalf("missing record %q in %+v", want, recs)
		}
	}

	// /health stays out — the app polls it every ~10s and recording it
	// would flush the ring
	resp, err := http.Get(url + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d, want 200", resp.StatusCode)
	}
	if len(records()) != 4 {
		t.Fatalf("ring grew on /health: %+v", records())
	}

	// the /logs/* endpoints themselves stay out too (the log's plumbing),
	// even when they answer 200
	req, _ := http.NewRequest(http.MethodGet, url+"/logs/requests", nil)
	req.Header.Set("Authorization", "Bearer k")
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("logs status = %d, want 200", resp2.StatusCode)
	}
	if len(records()) != 4 {
		t.Fatalf("ring grew on /logs/requests: %+v", records())
	}
}

func TestListStripsBodiesDetailKeeps(t *testing.T) {
	// the polled list must stay metadata-only (it travelled back over the
	// /rpc bridge every few seconds); bodies ride the detail endpoint
	url, records := testRouter(t, routerstate.State{APIKey: "k", CaptureBodies: true}, "")
	req, _ := http.NewRequest(http.MethodGet, url+"/", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	recs := records()
	if len(recs) != 1 || recs[0].ResHeaders == "" {
		t.Fatalf("ring = %+v, want one record with captured headers", recs)
	}
	seq := recs[0].Seq

	get := func(path string) (*http.Response, []byte) {
		r2, _ := http.NewRequest(http.MethodGet, url+path, nil)
		r2.Header.Set("Authorization", "Bearer k")
		resp2, err := http.DefaultClient.Do(r2)
		if err != nil {
			t.Fatal(err)
		}
		defer resp2.Body.Close()
		b, _ := io.ReadAll(resp2.Body)
		return resp2, b
	}

	_, listBody := get("/logs/requests")
	var listed []apiRecord
	if err := json.Unmarshal(listBody, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ResHeaders != "" || listed[0].ResBody != "" {
		t.Fatalf("list leaked bodies/headers: %+v", listed)
	}

	resp3, detailBody := get("/logs/request?seq=" + strconv.FormatInt(seq, 10))
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("detail status = %d, want 200", resp3.StatusCode)
	}
	var detail apiRecord
	if err := json.Unmarshal(detailBody, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Seq != seq || detail.ResHeaders == "" {
		t.Fatalf("detail = %+v, want the full record", detail)
	}

	resp4, _ := get("/logs/request?seq=99999")
	if resp4.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown seq status = %d, want 404", resp4.StatusCode)
	}
	resp5, _ := get("/logs/request")
	if resp5.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing seq status = %d, want 400", resp5.StatusCode)
	}
}

func TestRPCBodiesNotCaptured(t *testing.T) {
	// /rpc is bridge plumbing: recorded as metadata, bodies never kept
	url, records := testRouter(t, routerstate.State{APIKey: "k", CaptureBodies: true}, "")
	req, _ := http.NewRequest(http.MethodPost, url+"/rpc", strings.NewReader(`{"big":"payload"}`))
	req.Header.Set("Authorization", "Bearer k")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	recs := records()
	if len(recs) != 1 || recs[0].Path != "/rpc" {
		t.Fatalf("ring = %+v, want one /rpc record", recs)
	}
	if recs[0].ReqBody != "" || recs[0].ResBody != "" || recs[0].ReqHeaders != "" {
		t.Fatalf("/rpc bodies leaked into the ring: %+v", recs[0])
	}
}

func TestAwaitRefusalRecorded(t *testing.T) {
	// a generation request the app refuses during load-on-demand (503)
	// still lands in the ring — the log's promise is every request
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"value":{"served":false,"retry":false,"reason":"model is loading"}}`))
	}))
	t.Cleanup(bridge.Close)
	u, err := url.Parse(bridge.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	url, records := testRouter(t, routerstate.State{APIKey: "k", UIPort: port, EngineBase: "http://127.0.0.1:1"}, "")

	req, _ := http.NewRequest(http.MethodPost, url+"/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[]}`))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	recs := records()
	if len(recs) != 1 {
		t.Fatalf("ring = %+v, want the single refused request", recs)
	}
	rec := recs[0]
	if rec.Path != "/v1/chat/completions" || rec.Status != http.StatusServiceUnavailable || rec.Model != "m" {
		t.Fatalf("record = %+v, want the 503 chat request for model m", rec)
	}
}

func TestNoEngineV1RefusalRecorded(t *testing.T) {
	// with no engine configured the mux 503s /v1/* before proxyLogged —
	// the refusal must still land in the ring exactly once
	url, records := testRouter(t, routerstate.State{APIKey: "k"}, "")

	req, _ := http.NewRequest(http.MethodPost, url+"/v1/chat/completions", strings.NewReader(`{"model":"m"}`))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.StatusCode)
	}
	recs := records()
	if len(recs) != 1 || recs[0].Path != "/v1/chat/completions" || recs[0].Status != http.StatusServiceUnavailable {
		t.Fatalf("ring = %+v, want one recorded 503", recs)
	}
}

func TestNonGenPostReqBytes(t *testing.T) {
	// a non-generation POST (embeddings) never reads its body for a
	// profile — the ring must still record its size from ContentLength
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(engine.Close)
	url, records := testRouter(t, routerstate.State{APIKey: "k", EngineBase: engine.URL}, "")

	body := `{"input":"hello"}`
	req, _ := http.NewRequest(http.MethodPost, url+"/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer k")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	recs := records()
	if len(recs) != 1 {
		t.Fatalf("ring = %+v, want one embeddings record", recs)
	}
	if recs[0].ReqBytes != int64(len(body)) {
		t.Fatalf("req_bytes = %d, want %d (the posted body)", recs[0].ReqBytes, len(body))
	}
}

func TestHeadersCaptured(t *testing.T) {
	// with capture on, the request and response header dumps land in the
	// record — both for a normal request and for an auth refusal
	url, records := testRouter(t, routerstate.State{APIKey: "k", CaptureBodies: true}, "")

	req, _ := http.NewRequest(http.MethodGet, url+"/", nil)
	req.Header.Set("X-Test-Header", "yes")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// a /v1/* refusal with a bad key
	req2, _ := http.NewRequest(http.MethodPost, url+"/v1/chat/completions", strings.NewReader(`{}`))
	req2.Header.Set("Authorization", "Bearer wrong")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()

	recs := records()
	if len(recs) != 2 {
		t.Fatalf("ring = %+v, want two records", recs)
	}
	var ok, refusal apiRecord
	for _, rec := range recs {
		if rec.Path == "/" {
			ok = rec
		} else {
			refusal = rec
		}
	}
	if !strings.Contains(ok.ReqHeaders, "X-Test-Header: yes") {
		t.Fatalf("req_headers = %q, want the custom request header", ok.ReqHeaders)
	}
	if ok.ResHeaders == "" || !strings.Contains(ok.ResHeaders, "Content-Type") {
		t.Fatalf("res_headers = %q, want a response header dump", ok.ResHeaders)
	}
	if !strings.Contains(refusal.ReqHeaders, "Authorization: Bearer wrong") {
		t.Fatalf("refusal req_headers = %q, want the captured Authorization header", refusal.ReqHeaders)
	}
	if refusal.ResHeaders == "" {
		t.Fatal("refusal res_headers empty, want the 401 header dump")
	}
}

func TestV1RefusalRecorded(t *testing.T) {
	// /v1/* generation paths are skipped by recordAll (proxyLogged owns
	// them), so an auth refusal on them must be recorded by authed itself —
	// otherwise refused chat/completions calls vanish from the log
	url, records := testRouter(t, routerstate.State{APIKey: "k"}, "")
	req, _ := http.NewRequest(http.MethodPost, url+"/v1/chat/completions", strings.NewReader(`{}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	recs := records()
	if len(recs) != 1 || recs[0].Path != "/v1/chat/completions" || recs[0].Status != http.StatusUnauthorized || recs[0].Method != http.MethodPost {
		t.Fatalf("ring = %+v, want one 401 POST /v1/chat/completions record", recs)
	}

	// a refused non-/v1/* API path is recorded once by recordAll (not twice)
	req2, _ := http.NewRequest(http.MethodGet, url+"/status", nil)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	recs = records()
	if len(recs) != 2 {
		t.Fatalf("ring = %+v, want two records total", recs)
	}
	if recs[1].Path != "/status" || recs[1].Status != http.StatusUnauthorized {
		t.Fatalf("second record = %+v, want 401 /status", recs[1])
	}
}

func TestClearRequestsEmptiesRing(t *testing.T) {
	url, records := testRouter(t, routerstate.State{APIKey: "k"}, "")
	resp, err := http.Get(url + "/v1/models") // unauthed: recorded 401
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := len(records()); got != 1 {
		t.Fatalf("ring len = %d, want 1 before clear", got)
	}
	// unauthed clear is refused and leaves the ring intact
	req, _ := http.NewRequest(http.MethodPost, url+"/logs/requests/clear", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthed clear status = %d, want 401", resp.StatusCode)
	}
	if got := len(records()); got != 1 {
		t.Fatalf("ring len = %d after refused clear, want 1", got)
	}
	// authed clear empties the ring
	req, _ = http.NewRequest(http.MethodPost, url+"/logs/requests/clear", nil)
	req.Header.Set("Authorization", "Bearer k")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear status = %d, want 200", resp.StatusCode)
	}
	if got := len(records()); got != 0 {
		t.Fatalf("ring len = %d after clear, want 0", got)
	}
}

func TestClearDropsStaleCompletions(t *testing.T) {
	r := &Router{}
	started := make(chan struct{})
	release := make(chan struct{})
	handler := r.recordAll(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
	}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/status", nil))
	}()
	<-started // the request captured its epoch and is in flight
	rec := httptest.NewRecorder()
	r.clearRequests(rec, httptest.NewRequest(http.MethodPost, "/logs/requests/clear", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d, want 200", rec.Code)
	}
	close(release)
	<-done
	r.reqMu.Lock()
	n := len(r.reqs)
	r.reqMu.Unlock()
	if n != 0 {
		t.Fatalf("ring len = %d, want 0 — the pre-clear completion was re-appended", n)
	}
	// traffic after the clear is recorded as usual
	now := r.recordAll(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	now.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/status", nil))
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	if len(r.reqs) != 1 || r.reqs[0].Path != "/status" {
		t.Fatalf("ring = %+v, want one /status record from after the clear", r.reqs)
	}
	// the epoch guard itself: stale epoch dropped, current epoch kept
	r2 := &Router{}
	stale := r2.currentEpoch()
	r2.clearRequests(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/logs/requests/clear", nil))
	if r2.addRequestIfEpoch(apiRecord{Path: "/old"}, stale) {
		t.Fatal("record from before the clear was kept")
	}
	if !r2.addRequestIfEpoch(apiRecord{Path: "/new"}, r2.currentEpoch()) {
		t.Fatal("record from after the clear was dropped")
	}
}

func TestHealthAdvertisesBuild(t *testing.T) {
	url, _ := testRouter(t, routerstate.State{}, "")
	resp, err := http.Get(url + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("X-Splashrouter") != "splashrouter" {
		t.Fatal("missing X-Splashrouter marker")
	}
	if id := BuildID(); id != "" && resp.Header.Get("X-Splashrouter-Build") != id {
		t.Fatalf("build header = %q, want %q", resp.Header.Get("X-Splashrouter-Build"), id)
	}
}
