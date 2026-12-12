package splash

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// BenchmarkRequest is one configurable benchmark test: phase "prefill"
// (the prompt is processed, no output budget) or "decode" (the prompt is
// processed and up to MaxTokens are generated at Temperature).
// ID identifies the saved benchmark (the UI keeps a list of these).
type BenchmarkRequest struct {
	ID          string  `json:"id"`    // client-chosen id for saved benchmarks
	Phase       string  `json:"phase"` // "prefill" | "decode"
	Prompt      string  `json:"prompt"`
	MaxTokens   int     `json:"max_tokens"`  // decode only: max new tokens (0 → 64)
	Temperature float64 `json:"temperature"` // decode only: (0 → 0.7)
}

// BenchmarkResult is one benchmark test's outcome: how many prompt tokens
// were processed, how many tokens were generated (decode only), the
// wall time and tok/s over prompt + generated tokens.
type BenchmarkResult struct {
	ID              string  `json:"id"` // the request's id, for result → benchmark matching
	Phase           string  `json:"phase"`
	Model           string  `json:"model"` // the engine-side model id used
	PromptTokens    int     `json:"prompt_tokens"`
	GeneratedTokens int     `json:"generated_tokens"`
	TokS            float64 `json:"tok_s"`
	Ms              int64   `json:"ms"`
	Text            string  `json:"text"`
	Err             string  `json:"err"`
}

// Benchmark runs the given tests against the served model. Prefill and
// decode tests may be mixed and run together (in parallel, results in
// request order).
func (a API) Benchmark(reqs []BenchmarkRequest) ([]BenchmarkResult, error) {
	a.svc.mu.RLock()
	model := a.svc.model
	a.svc.mu.RUnlock()
	if model == "" {
		return nil, fmt.Errorf("no model served — load one first")
	}
	if len(reqs) == 0 {
		return []BenchmarkResult{}, nil
	}
	res := make([]BenchmarkResult, len(reqs))
	var wg sync.WaitGroup
	for i := range reqs {
		wg.Add(1)
		go func(i int, r BenchmarkRequest) {
			defer wg.Done()
			tr, err := a.runBenchmarkTask(r)
			if err != nil {
				tr.Err = err.Error()
			}
			res[i] = tr
		}(i, reqs[i])
	}
	wg.Wait()
	return res, nil
}

// runBenchmarkTask runs one benchmark test: a prefill sends the prompt
// with no output budget (max_tokens 0); a decode sends the prompt with
// the configured max_tokens (default 64) and temperature (default 0.7).
func (a API) runBenchmarkTask(r BenchmarkRequest) (BenchmarkResult, error) {
	var res BenchmarkResult
	a.svc.mu.RLock()
	model := a.svc.model
	client := a.svc.client
	a.svc.mu.RUnlock()
	if model == "" {
		return res, fmt.Errorf("no model served — load one first")
	}
	if r.Phase != "prefill" && r.Phase != "decode" {
		return res, fmt.Errorf("unknown phase %q", r.Phase)
	}
	engineID := a.svc.EngineModelID(model)
	if engineID == "" {
		engineID = "local/" + model // splash namespace is the fallback
	}
	res.ID = r.ID
	res.Phase = r.Phase
	res.Model = engineID
	prompt := r.Prompt
	if strings.TrimSpace(prompt) == "" {
		prompt = "Explain why the sky is blue in one sentence."
	}
	payload := map[string]any{
		"model":      engineID,
		"messages":   []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens": 0,
		"stream":     false,
	}
	if r.Phase == "decode" {
		maxTokens := r.MaxTokens
		if maxTokens <= 0 {
			maxTokens = 64
		}
		temp := r.Temperature
		if temp == 0 {
			temp = 0.7
		}
		payload["max_tokens"] = maxTokens
		payload["temperature"] = temp
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	start := time.Now()
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := client.doLong(ctx, "POST", "/v1/chat/completions", payload, &out, 70*time.Second); err != nil {
		return res, err
	}
	if len(out.Choices) > 0 {
		res.Text = strings.TrimSpace(out.Choices[0].Message.Content)
	}
	res.PromptTokens = int(out.Usage.PromptTokens)
	res.GeneratedTokens = int(out.Usage.CompletionTokens)
	if res.GeneratedTokens == 0 && res.Text != "" {
		// engines without usage: estimate by whitespace chunks
		res.GeneratedTokens = len(strings.Fields(res.Text))
	}
	elapsed := time.Since(start)
	res.Ms = elapsed.Milliseconds()
	total := res.PromptTokens + res.GeneratedTokens
	if total > 0 && elapsed.Seconds() > 0 {
		res.TokS = float64(total) / elapsed.Seconds()
	}
	return res, nil
}

// benchmarkStoreKey is the store setting holding the saved benchmark
// definitions as JSON.
const benchmarkStoreKey = "benchmarks"

// ListBenchmarks returns the saved benchmark definitions (the list the
// UI keeps; empty when none are saved).
func (a API) ListBenchmarks() ([]BenchmarkRequest, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	raw, err := st.GetSetting(benchmarkStoreKey)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return []BenchmarkRequest{}, nil
	}
	var reqs []BenchmarkRequest
	if err := json.Unmarshal([]byte(raw), &reqs); err != nil {
		return nil, fmt.Errorf("invalid saved benchmarks: %w", err)
	}
	return reqs, nil
}

// SaveBenchmarks replaces the saved benchmark definitions.
func (a API) SaveBenchmarks(reqs []BenchmarkRequest) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	data, err := json.Marshal(reqs)
	if err != nil {
		return err
	}
	return st.SetSetting(benchmarkStoreKey, string(data))
}
