package apiserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"splashmanager/store"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(st, func() string { return "http://127.0.0.1:1" })
}

func post(path string, body map[string]any) *http.Request {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func bodyMap(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("body not json: %s", b)
	}
	return m
}

func TestApplyProfileInjection(t *testing.T) {
	s := newTestServer(t)
	if err := s.st.SaveProfile(store.Profile{ID: "p", Name: "Precise",
		Fields: map[string]any{"temperature": 0.2, "top_p": 0.9, "reasoning_effort": "high", "min_p": ""}}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetModelProfile("m1", "p"); err != nil {
		t.Fatal(err)
	}

	// client-set fields win; omitted ones are injected
	r := post("/v1/chat/completions", map[string]any{"model": "m1", "temperature": 0.7, "messages": []any{}})
	s.applyProfile(r)
	m := bodyMap(t, r)
	if m["temperature"] != 0.7 {
		t.Fatalf("client temperature overwritten: %v", m["temperature"])
	}
	if m["top_p"] != 0.9 || m["reasoning_effort"] != "high" {
		t.Fatalf("injection missing: %v", m)
	}
	if _, ok := m["min_p"]; ok {
		t.Fatal("empty profile field injected")
	}
	if r.ContentLength <= 0 {
		t.Fatal("content length not updated")
	}
}

func TestApplyProfileDefaultAndDialects(t *testing.T) {
	s := newTestServer(t)
	if err := s.st.SaveProfile(store.Profile{ID: "p", Name: "P",
		Fields: map[string]any{"temperature": 0.3, "min_p": 0.05, "reasoning_effort": "low", "seed": -1}}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetSetting("default_profile", "p"); err != nil {
		t.Fatal(err)
	}

	// default profile applies to unassigned models (OpenAI dialect: all fields)
	r := post("/v1/chat/completions", map[string]any{"model": "other"})
	s.applyProfile(r)
	m := bodyMap(t, r)
	if m["temperature"] != 0.3 || m["reasoning_effort"] != "low" || m["seed"] != float64(-1) {
		t.Fatalf("openai injection: %v", m)
	}

	// Anthropic dialect: only temperature/top_p/top_k
	r2 := post("/v1/messages", map[string]any{"model": "other"})
	s.applyProfile(r2)
	m2 := bodyMap(t, r2)
	if m2["temperature"] != 0.3 {
		t.Fatalf("anthropic temperature: %v", m2)
	}
	if _, ok := m2["reasoning_effort"]; ok {
		t.Fatal("reasoning_effort injected on Anthropic dialect")
	}
	if _, ok := m2["min_p"]; ok {
		t.Fatal("min_p injected on Anthropic dialect")
	}
}

func TestApplyProfileNoProfilePassesThrough(t *testing.T) {
	s := newTestServer(t)
	r := post("/v1/chat/completions", map[string]any{"model": "local/x", "temperature": 1})
	before, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(before))
	s.applyProfile(r)
	after, _ := io.ReadAll(r.Body)
	if !bytes.Equal(before, after) {
		t.Fatalf("body changed without profile: %s", after)
	}
}

func TestModelRewriteToEngineName(t *testing.T) {
	s := newTestServer(t)
	// a bare registry id is rewritten to the engine's local/<id> name
	r := post("/v1/chat/completions", map[string]any{"model": "x", "temperature": 1})
	s.applyProfile(r)
	if m := bodyMap(t, r); m["model"] != "local/x" {
		t.Fatalf("bare id not rewritten: %v", m)
	}
	// an already-local id passes through untouched
	r2 := post("/v1/messages", map[string]any{"model": "local/x"})
	before, _ := io.ReadAll(r2.Body)
	r2.Body = io.NopCloser(bytes.NewReader(before))
	s.applyProfile(r2)
	after, _ := io.ReadAll(r2.Body)
	if !bytes.Equal(before, after) {
		t.Fatalf("local id body changed: %s", after)
	}
}

func TestAuthedRPCCorrectAndWrongKey(t *testing.T) {
	s := newTestServer(t)
	h := s.authed(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), "splashserver")

	wrong := httptest.NewRequest(http.MethodPost, "/rpc", nil)
	wrong.Header.Set("Authorization", "Bearer wrong")
	wrongOut := httptest.NewRecorder()
	h.ServeHTTP(wrongOut, wrong)
	if wrongOut.Code != http.StatusUnauthorized {
		t.Fatalf("wrong key status = %d, want 401", wrongOut.Code)
	}

	correct := httptest.NewRequest(http.MethodPost, "/rpc", nil)
	correct.Header.Set("Authorization", "Bearer splashserver")
	correctOut := httptest.NewRecorder()
	h.ServeHTTP(correctOut, correct)
	if correctOut.Code != http.StatusNoContent {
		t.Fatalf("correct key status = %d, want 204", correctOut.Code)
	}
}

func TestProxyAutoLoad(t *testing.T) {
	s := newTestServer(t)
	s.SetAutoLoad(func(string) (string, bool) { return "model loading", true })
	// the relay holds a loading model's request: the client gives up here
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	s.proxy(w, post("/v1/chat/completions", map[string]any{"model": "m1"}).WithContext(ctx))
	if w.Code != 503 {
		t.Fatalf("status %d", w.Code)
	}
	if w.Header().Get("Retry-After") != "10" {
		t.Fatalf("retry-after: %q", w.Header().Get("Retry-After"))
	}
	if !strings.Contains(w.Body.String(), "model_not_served: model loading") {
		t.Fatalf("body: %s", w.Body.String())
	}
	// nothing to report: the request is proxied (engine down here → the
	// proxy's own 503)
	s.SetAutoLoad(func(string) (string, bool) { return "", false })
	w2 := httptest.NewRecorder()
	s.proxy(w2, post("/v1/messages", map[string]any{"model": "m1"}))
	if w2.Code != 503 {
		t.Fatalf("status %d", w2.Code)
	}
}

func TestAppModelsBothEndpoints(t *testing.T) {
	s := newTestServer(t)
	if err := s.st.UpsertModel(store.Model{ID: "m1", Family: "gemma", Quant: "q4", Path: "/m1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.UpsertModel(store.Model{ID: "m2", Family: "qwen", Quant: "q8", Path: "/m2"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/models", "/v1/models"} {
		w := httptest.NewRecorder()
		s.appModels(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: status %d", path, w.Code)
		}
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(out.Data) != 2 {
			t.Fatalf("%s: %d models", path, len(out.Data))
		}
		// both dialects on the same response
		for _, want := range []string{"id", "object", "created", "owned_by", "type", "display_name", "created_at", "served", "family", "quant", "format"} {
			if _, ok := out.Data[0][want]; !ok {
				t.Fatalf("%s: missing field %q in %v", path, want, out.Data[0])
			}
		}
	}
}

func TestWebRootDoesNotCaptureModelsForBrowser(t *testing.T) {
	s := newTestServer(t)
	if err := s.st.UpsertModel(store.Model{ID: "m1", Family: "qwen", Path: "/m1"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	w := httptest.NewRecorder()
	s.webRoot(w, req, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.appModels(w, r)
	}))
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("content type: %q body=%s", got, w.Body.String())
	}
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 1 || out.Data[0]["id"] != "m1" {
		t.Fatalf("models: %+v", out.Data)
	}
}

// Drafts are DFlash2 helper weights, not standalone models: the /v1 and
// /models API lists must omit them while non-draft models remain.
func TestAppModelsHidesDrafts(t *testing.T) {
	s := newTestServer(t)
	models := []store.Model{
		{ID: "gemma3", Family: "gemma", Quant: "q4", Path: "/models/gemma3"},
		{ID: "gemma3-dflash2", Family: "gemma", Quant: "dflash2", Path: "/models/gemma3/flash/gemma3-dflash2"},
		{ID: "qwen3", Family: "qwen", Quant: "q2", Path: "/models/qwen3/qwen3-flash-draft"},
		{ID: "audio-tokenizer", Family: "higgs_audio_v2_tokenizer", Path: "/models/audio-tokenizer"},
	}
	for _, m := range models {
		if err := s.st.UpsertModel(m); err != nil {
			t.Fatal(err)
		}
	}

	for _, path := range []string{"/models", "/v1/models"} {
		w := httptest.NewRecorder()
		s.appModels(w, httptest.NewRequest(http.MethodGet, path, nil))
		var out struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(out.Data) != 1 {
			t.Fatalf("%s: expected 1 model, got %d (%v)", path, len(out.Data), out.Data)
		}
		got := out.Data[0]["id"]
		if got != "gemma3" {
			t.Fatalf("%s: kept unexpected model %v", path, got)
		}
	}
}
