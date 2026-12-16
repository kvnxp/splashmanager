package splash

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// benchReq is one recorded /v1/chat/completions request.
type benchReq struct {
	Model         string
	Prompt        string
	MaxTokens     *int
	Temperature   *float64
	Stream        *bool
	StreamOptions map[string]any
}

// fakeBenchmarkEngine answers /v1/chat/completions with an SSE stream:
// three content deltas, a usage chunk (5,000 prompt / 5 generated tokens)
// and [DONE]. Requests are recorded.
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
			MaxTokens     *int           `json:"max_tokens"`
			Temperature   *float64       `json:"temperature"`
			Stream        *bool          `json:"stream"`
			StreamOptions map[string]any `json:"stream_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk-t" {
			t.Errorf("auth: %q", got)
		}
		*recorded = append(*recorded, benchReq{
			Model: body.Model, Prompt: body.Messages[0].Content,
			MaxTokens: body.MaxTokens, Temperature: body.Temperature,
			Stream: body.Stream, StreamOptions: body.StreamOptions,
		})
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flush := w.(http.Flusher)
		for _, d := range []string{"Hello ", "there ", "again"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", d)
			flush.Flush()
		}
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":5000,\"completion_tokens\":5}}\n\n")
		flush.Flush()
		fmt.Fprint(w, "data: [DONE]\n\n")
		flush.Flush()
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
	api.svc.pm.status = "ready"
	api.svc.pm.mu.Unlock()
	return api
}

// TestBenchmarkUnified: the unified request streams with the defaults
// (max_tokens 256, temperature 0.7, usage included), an empty prompt
// generates the ~5k-token benchmark prompt (random run id), and the SSE
// parse yields token counts, text and both speeds.
func TestBenchmarkUnified(t *testing.T) {
	var recorded []benchReq
	srv := fakeBenchmarkEngine(t, &recorded)
	defer srv.Close()
	api := testBenchmarkService(t, srv)

	res, err := api.Benchmark([]BenchmarkRequest{{ID: "u1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 {
		t.Fatalf("results: %d", len(res))
	}
	r := res[0]
	if r.ID != "u1" || r.Model != "unsloth/gpt-oss-20b-GGUF" || r.Err != "" {
		t.Errorf("result: %+v", r)
	}
	if r.PromptTokens != 5000 || r.GeneratedTokens != 5 || r.Text != "Hello there again" {
		t.Errorf("counts/text: %+v", r)
	}
	if r.TTFTMs < 0 || r.TotalMs < 0 || r.DecodeMs < 0 {
		t.Errorf("timings: %+v", r)
	}
	if r.PrefillTokS <= 0 || r.DecodeTokS <= 0 {
		t.Errorf("speeds: %+v", r)
	}
	if len(recorded) != 1 {
		t.Fatalf("requests: %d", len(recorded))
	}
	req := recorded[0]
	if req.Stream == nil || !*req.Stream {
		t.Errorf("stream flag: %+v", req)
	}
	if req.MaxTokens == nil || *req.MaxTokens != 256 {
		t.Errorf("default max_tokens: %+v", req.MaxTokens)
	}
	if req.Temperature == nil || *req.Temperature != 0.7 {
		t.Errorf("default temperature: %+v", req.Temperature)
	}
	if opts, _ := req.StreamOptions["include_usage"].(bool); !opts {
		t.Errorf("stream_options: %+v", req.StreamOptions)
	}
	if !strings.HasPrefix(req.Prompt, "Benchmark run ") {
		t.Errorf("generated prompt: %.60q", req.Prompt)
	}
	if len(req.Prompt) < 5000 {
		t.Errorf("generated prompt too short: %d chars", len(req.Prompt))
	}
}

// TestBenchmarkCustomRequest: an explicit prompt and settings are sent as
// given (no generated prompt, custom max_tokens/temperature).
func TestBenchmarkCustomRequest(t *testing.T) {
	var recorded []benchReq
	srv := fakeBenchmarkEngine(t, &recorded)
	defer srv.Close()
	api := testBenchmarkService(t, srv)

	res, err := api.Benchmark([]BenchmarkRequest{
		{ID: "c1", Prompt: "hi", MaxTokens: 32, Temperature: 0.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Err != "" || res[0].PromptTokens != 5000 {
		t.Fatalf("result: %+v", res)
	}
	if len(recorded) != 1 {
		t.Fatalf("requests: %d", len(recorded))
	}
	if recorded[0].Prompt != "hi" {
		t.Errorf("prompt: %q", recorded[0].Prompt)
	}
	if recorded[0].MaxTokens == nil || *recorded[0].MaxTokens != 32 {
		t.Errorf("max_tokens: %+v", recorded[0].MaxTokens)
	}
	if recorded[0].Temperature == nil || *recorded[0].Temperature != 0.5 {
		t.Errorf("temperature: %+v", recorded[0].Temperature)
	}
}

// TestBenchmarkNoModel: without a served model the batch errors.
func TestBenchmarkNoModel(t *testing.T) {
	api := newEngineTestService(t)
	if _, err := api.Benchmark([]BenchmarkRequest{{ID: "x"}}); err == nil || err.Error() != "no model served — load one first" {
		t.Fatalf("want no-model error, got %v", err)
	}
}

// TestBenchmarkAfterEngineSwitch: right after an engine switch the poll
// snapshot (svc.model) is still stale — empty, the old engine just went
// offline — while the process manager is already ready on the new model.
// The benchmark must target the process manager's served model (mapped
// through EngineModelID), not the stale snapshot.
func TestBenchmarkAfterEngineSwitch(t *testing.T) {
	var recorded []benchReq
	srv := fakeBenchmarkEngine(t, &recorded)
	defer srv.Close()
	api := newEngineTestService(t)
	api.svc.SetBase(srv.URL)
	api.svc.client.SetAuthKey("sk-t")
	api.svc.mu.Lock()
	api.svc.model = "" // poll snapshot: the old engine just went offline
	api.svc.mu.Unlock()
	api.svc.pm.mu.Lock()
	api.svc.pm.curKind = EngineMLXServe
	api.svc.pm.loadID = "unsloth/gpt-oss-20b-GGUF"
	api.svc.pm.engineID = "gpt-oss-20b-GGUF" // mlx-serve names it by the dir basename
	api.svc.pm.status = "ready"
	api.svc.pm.mu.Unlock()

	res, err := api.Benchmark([]BenchmarkRequest{{ID: "s1", Prompt: "hi"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Err != "" || res[0].Model != "gpt-oss-20b-GGUF" {
		t.Fatalf("result: %+v", res)
	}
	if len(recorded) != 1 || recorded[0].Model != "gpt-oss-20b-GGUF" {
		t.Fatalf("requests: %+v", recorded)
	}
}

// TestBenchmarkPromptUnique: two generated prompts differ in their run id
// (prefix-cache defeat).
func TestBenchmarkPromptUnique(t *testing.T) {
	a, b := benchmarkPrompt(""), benchmarkPrompt("")
	if a == b {
		t.Fatal("generated prompts must differ (random run id)")
	}
	if !strings.HasPrefix(a, "Benchmark run ") || !strings.HasPrefix(b, "Benchmark run ") {
		t.Errorf("prompt headers: %.40q / %.40q", a, b)
	}
}

// TestBenchmark10kVariant: the 10k variant generates a longer prompt ending
// in the science question, and the run records the usual timings/speeds.
func TestBenchmark10kVariant(t *testing.T) {
	var recorded []benchReq
	srv := fakeBenchmarkEngine(t, &recorded)
	defer srv.Close()
	api := testBenchmarkService(t, srv)

	res, err := api.Benchmark([]BenchmarkRequest{{ID: "k1", Variant: "10k"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Err != "" || res[0].PromptTokens != 5000 {
		t.Fatalf("result: %+v", res)
	}
	if res[0].PrefillTokS <= 0 || res[0].DecodeTokS <= 0 {
		t.Errorf("speeds: %+v", res[0])
	}
	if len(recorded) != 1 {
		t.Fatalf("requests: %d", len(recorded))
	}
	p := recorded[0].Prompt
	if !strings.HasPrefix(p, "Benchmark run ") {
		t.Errorf("prompt header: %.60q", p)
	}
	if !strings.Contains(p, "science question") {
		t.Errorf("missing science question: %.80q", p)
	}
	if len(p) <= len(benchmarkPrompt("")) {
		t.Errorf("10k prompt not longer than 5k: %d vs %d", len(p), len(benchmarkPrompt("")))
	}
}
