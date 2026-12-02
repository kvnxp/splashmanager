package splash

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestTestPrompt: one round trip parses the OpenAI reply and derives the
// throughput; a not-served engine errors with the engine's message.
func TestTestPrompt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			if got := r.Header.Get("Authorization"); got != "Bearer sk-t" {
				t.Errorf("auth: %q", got)
			}
			w.Write([]byte(`{"choices":[{"message":{"content":"The sky is blue because air scatters blue light."}}],"usage":{"completion_tokens":13}}`))
			return
		}
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()
	api := newEngineTestService(t)
	api.svc.SetBase(srv.URL)
	api.svc.client.SetAuthKey("sk-t")
	api.svc.mu.Lock()
	api.svc.model = "unsloth/gpt-oss-20b-GGUF"
	api.svc.mu.Unlock()
	api.svc.pm.mu.Lock()
	api.svc.pm.curKind = EngineLlamaCpp
	api.svc.pm.loadID = "unsloth/gpt-oss-20b-GGUF"
	api.svc.pm.mu.Unlock()

	res, err := api.TestPrompt("why is the sky blue?")
	if err != nil {
		t.Fatal(err)
	}
	if res.Model != "unsloth/gpt-oss-20b-GGUF" {
		t.Errorf("model: %q", res.Model)
	}
	if res.Text != "The sky is blue because air scatters blue light." {
		t.Errorf("text: %q", res.Text)
	}
	if res.Tokens != 13 || res.TokS <= 0 || res.Ms < 0 {
		t.Errorf("stats: %+v", res)
	}
	// no model served → clear error
	api.svc.mu.Lock()
	api.svc.model = ""
	api.svc.mu.Unlock()
	if _, err := api.TestPrompt("hi"); err == nil || err.Error() != "no model served — load one first" {
		t.Fatalf("want no-model error, got %v", err)
	}
}
