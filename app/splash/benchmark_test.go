package splash

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// benchReq is one recorded /v1/chat/completions request.
type benchReq struct {
	Model       string
	Prompt      string
	MaxTokens   *int
	Temperature *float64
}

// fakeBenchmarkEngine answers /v1/chat/completions: a request with
// max_tokens 0 gets usage only (prefill), any other gets a choice with
// five generated tokens (decode). Requests are recorded.
func fakeBenchmarkEngine(t *testing.T, recorded *[]benchReq) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			MaxTokens   *int     `json:"max_tokens"`
			Temperature *float64 `json:"temperature"`
			Stream      *bool    `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-t" {
			t.Errorf("auth: %q", got)
		}
		*recorded = append(*recorded, benchReq{Model: body.Model, Prompt: body.Messages[0].Content, MaxTokens: body.MaxTokens, Temperature: body.Temperature})
		if body.MaxTokens != nil && *body.MaxTokens == 0 {
			w.Write([]byte(`{"usage":{"prompt_tokens":12}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"Hello there"}}],"usage":{"prompt_tokens":12,"completion_tokens":5}}`))
	}))
}

func testBenchmarkService(t *testing.T, srv *httptest.Server) API {
	t.Helper()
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
	return api
}

// TestBenchmark: prefill and decode requests in one call, results in
// order with prompt/generated token counts, text (decode only) and no
// per-test error.
func TestBenchmark(t *testing.T) {
	var recorded []benchReq
	srv := fakeBenchmarkEngine(t, &recorded)
	defer srv.Close()
	api := testBenchmarkService(t, srv)

	res, err := api.Benchmark([]BenchmarkRequest{
		{ID: "p1", Phase: "prefill", Prompt: "hi"},
		{ID: "d1", Phase: "decode", Prompt: "hi", MaxTokens: 32, Temperature: 0.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 {
		t.Fatalf("results: %d", len(res))
	}
	if res[0].ID != "p1" || res[1].ID != "d1" {
		t.Errorf("result ids: %q %q", res[0].ID, res[1].ID)
	}
	// prefill: prompt tokens only, no text, no error
	if res[0].Phase != "prefill" || res[0].Model != "unsloth/gpt-oss-20b-GGUF" ||
		res[0].PromptTokens != 12 || res[0].GeneratedTokens != 0 || res[0].Text != "" || res[0].Err != "" {
		t.Errorf("prefill result: %+v", res[0])
	}
	// decode: generated tokens, text, no error
	if res[1].Phase != "decode" || res[1].PromptTokens != 12 || res[1].GeneratedTokens != 5 ||
		res[1].Text != "Hello there" || res[1].Err != "" {
		t.Errorf("decode result: %+v", res[1])
	}
	if res[1].TokS <= 0 || res[1].Ms < 0 {
		t.Errorf("decode stats: %+v", res[1])
	}
	if len(recorded) != 2 {
		t.Fatalf("requests: %d", len(recorded))
	}
	// prefill sent max_tokens 0, decode sent the custom max_tokens/temperature
	// (request order is not deterministic — the tests run in parallel)
	foundPre, foundDec := false, false
	for _, r := range recorded {
		if r.MaxTokens != nil && *r.MaxTokens == 0 && !foundPre {
			foundPre = true
		}
		if r.MaxTokens != nil && *r.MaxTokens == 32 && r.Temperature != nil && *r.Temperature == 0.5 {
			foundDec = true
		}
	}
	if !foundPre || !foundDec {
		t.Errorf("recorded: %+v", recorded)
	}
}

// TestBenchmarkDefaultPrompt: an empty prompt falls back to the default
// one, and defaults (max_tokens 64, temperature 0.7) apply for a decode
// without options.
func TestBenchmarkDefaultPrompt(t *testing.T) {
	var recorded []benchReq
	srv := fakeBenchmarkEngine(t, &recorded)
	defer srv.Close()
	api := testBenchmarkService(t, srv)

	res, err := api.Benchmark([]BenchmarkRequest{{Phase: "decode"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Err != "" {
		t.Fatalf("result: %+v", res)
	}
	if len(recorded) != 1 {
		t.Fatalf("requests: %d", len(recorded))
	}
	if recorded[0].Prompt != "Explain why the sky is blue in one sentence." {
		t.Errorf("default prompt: %v", recorded[0].Prompt)
	}
	if recorded[0].MaxTokens == nil || *recorded[0].MaxTokens != 64 {
		t.Errorf("default max_tokens: %v", recorded[0].MaxTokens)
	}
	if recorded[0].Temperature == nil || *recorded[0].Temperature != 0.7 {
		t.Errorf("default temperature: %v", recorded[0].Temperature)
	}
}

// TestBenchmarkNoModel: without a served model the batch errors.
func TestBenchmarkNoModel(t *testing.T) {
	api := newEngineTestService(t)
	if _, err := api.Benchmark([]BenchmarkRequest{{Phase: "prefill"}}); err == nil || err.Error() != "no model served — load one first" {
		t.Fatalf("want no-model error, got %v", err)
	}
}

// TestBenchmarkDefaults: with an empty store the three seed benchmarks
// are listed (prefill speed, decode speed, long context); once a list
// is saved it is returned unchanged — no seeding on top of it.
func TestBenchmarkDefaults(t *testing.T) {
	api := newEngineTestService(t)
	got, err := api.ListBenchmarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("defaults: %d", len(got))
	}
	if got[0].ID != "default-prefill" || got[0].Phase != "prefill" || got[0].MaxTokens != 0 {
		t.Errorf("prefill default: %+v", got[0])
	}
	if got[1].ID != "default-decode" || got[1].Phase != "decode" || got[1].MaxTokens != 64 || got[1].Temperature != 0.7 {
		t.Errorf("decode default: %+v", got[1])
	}
	if got[2].ID != "default-longctx" || got[2].Phase != "decode" {
		t.Errorf("long-context default: %+v", got[2])
	}
	// the long prompts must actually be long (they stress prefill)
	if len(got[0].Prompt) < 500 || len(got[2].Prompt) < 500 {
		t.Errorf("default prompts too short: %d / %d", len(got[0].Prompt), len(got[2].Prompt))
	}
	// a saved list wins over the seeds
	if err := api.SaveBenchmarks([]BenchmarkRequest{{ID: "mine", Phase: "decode", Prompt: "x"}}); err != nil {
		t.Fatal(err)
	}
	got, err = api.ListBenchmarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "mine" {
		t.Fatalf("saved list must not be seeded: %+v", got)
	}
}

// TestBenchmarkSaveList: saved benchmark definitions round-trip
// through the store (SaveBenchmarks replaces the list, ListBenchmarks
// returns it).
func TestBenchmarkSaveList(t *testing.T) {
	api := newEngineTestService(t)
	reqs := []BenchmarkRequest{
		{ID: "b1", Phase: "prefill", Prompt: "hi", MaxTokens: 0, Temperature: 0},
		{ID: "b2", Phase: "decode", Prompt: "hi", MaxTokens: 16, Temperature: 0.5},
	}
	if err := api.SaveBenchmarks(reqs); err != nil {
		t.Fatal(err)
	}
	got, err := api.ListBenchmarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "b1" || got[0].Phase != "prefill" ||
		got[1].ID != "b2" || got[1].Phase != "decode" || got[1].MaxTokens != 16 || got[1].Temperature != 0.5 {
		t.Fatalf("saved: %+v", got)
	}
	// replace with a single decode
	reqs2 := []BenchmarkRequest{{ID: "b3", Phase: "decode", Prompt: "x", MaxTokens: 8, Temperature: 0.1}}
	if err := api.SaveBenchmarks(reqs2); err != nil {
		t.Fatal(err)
	}
	got, err = api.ListBenchmarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "b3" || got[0].MaxTokens != 8 || got[0].Temperature != 0.1 {
		t.Fatalf("replaced: %+v", got)
	}
}
