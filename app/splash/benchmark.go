package splash

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"time"
)

// BenchmarkRequest is one unified benchmark test: a single streaming chat
// completion. An empty Prompt generates the benchmark prompt for the
// variant (benchmarkPrompt — a random run id defeats any prefix cache):
// "" / "5k" → ~5,000-token essay prompt, "10k" → ~10,000-token passage
// ending in a science question. MaxTokens (0 → 256) and Temperature
// (0 → 0.7) configure the generation. ID identifies the request in the
// results.
type BenchmarkRequest struct {
	ID          string  `json:"id"`
	Variant     string  `json:"variant"`     // "" | "5k" | "10k"
	Prompt      string  `json:"prompt"`      // "" → generated prompt for the variant
	MaxTokens   int     `json:"max_tokens"`  // 0 → 256
	Temperature float64 `json:"temperature"` // 0 → 0.7
}

// BenchmarkResult is one unified test's outcome from a single streaming
// request: the prompt/generated token counts, the time to the first token
// (TTFT — the prefill phase), the decode time (first token → stream end),
// and the two speeds they produce.
type BenchmarkResult struct {
	ID              string  `json:"id"` // the request's id, for result → request matching
	Model           string  `json:"model"`
	PromptTokens    int     `json:"prompt_tokens"`
	GeneratedTokens int     `json:"generated_tokens"`
	TTFTMs          int64   `json:"ttft_ms"`       // request start → first token
	PrefillTokS     float64 `json:"prefill_tok_s"` // prompt tokens / TTFT
	DecodeTokS      float64 `json:"decode_tok_s"`  // (generated − 1) / decode time
	DecodeMs        int64   `json:"decode_ms"`     // first token → stream end
	TotalMs         int64   `json:"total_ms"`      // whole request
	Text            string  `json:"text"`
	Err             string  `json:"err"`
}

// servedModel returns the model id to benchmark against. The poll loop
// refreshes svc.model every 2 s, so right after an engine switch — when
// AutoLoad already reports the model served — the snapshot can still be
// empty (the poll Health check fails against the dying old engine) or the
// previous model. The process manager is the authority: when it is ready,
// its loadID is the served registry id.
func (a API) servedModel() string {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm != nil && pm.Status() == "ready" {
		if id := pm.Serving(); id != "" {
			return id
		}
	}
	a.svc.mu.RLock()
	defer a.svc.mu.RUnlock()
	return a.svc.model
}

// pushBenchmarkLog records a benchmark failure in the app logs so the Logs
// view shows what happened when a test never reaches the engine.
func (a API) pushBenchmarkLog(text string) {
	if a.svc.logs != nil {
		a.svc.logs.Push("app", "benchmark: "+text)
	}
}

// Benchmark runs the given tests against the served model, sequentially,
// results in request order.
func (a API) Benchmark(reqs []BenchmarkRequest) ([]BenchmarkResult, error) {
	model := a.servedModel()
	if model == "" {
		const msg = "no model served — load one first"
		a.pushBenchmarkLog(msg)
		return nil, fmt.Errorf("%s", msg)
	}
	res := make([]BenchmarkResult, len(reqs))
	for i := range reqs {
		tr, err := a.runBenchmarkTask(reqs[i])
		if err != nil {
			tr.Err = err.Error()
			a.pushBenchmarkLog(reqs[i].ID + ": " + err.Error())
		}
		res[i] = tr
	}
	return res, nil
}

// runBenchmarkTask runs one unified test: one streaming chat completion
// (max_tokens default 256, temperature default 0.7, usage included) whose
// SSE body is parsed for the first-token time, the decode window and the
// token counts.
func (a API) runBenchmarkTask(r BenchmarkRequest) (BenchmarkResult, error) {
	var res BenchmarkResult
	res.ID = r.ID
	model := a.servedModel()
	a.svc.mu.RLock()
	client := a.svc.client
	a.svc.mu.RUnlock()
	if model == "" {
		return res, fmt.Errorf("no model served — load one first")
	}
	engineID := a.svc.EngineModelID(model)
	if engineID == "" {
		engineID = "local/" + model // splash namespace is the fallback
	}
	res.Model = engineID
	prompt := r.Prompt
	if strings.TrimSpace(prompt) == "" {
		prompt = benchmarkPrompt(r.Variant)
	}
	maxTokens := r.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 256
	}
	temp := r.Temperature
	if temp == 0 {
		temp = 0.7
	}
	payload := map[string]any{
		"model":          engineID,
		"messages":       []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens":     maxTokens,
		"temperature":    temp,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	start := time.Now()
	resp, err := client.streamPost(ctx, "/v1/chat/completions", payload, 70*time.Second)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()

	var (
		text   strings.Builder
		chunks int
		ttft   time.Duration = -1
		usage  struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
		}
	)
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int64 `json:"prompt_tokens"`
				CompletionTokens int64 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if chunk.Usage != nil {
			usage.PromptTokens = chunk.Usage.PromptTokens
			usage.CompletionTokens = chunk.Usage.CompletionTokens
		}
		for _, ch := range chunk.Choices {
			delta := ch.Delta.Content
			if delta == "" {
				delta = ch.Delta.ReasoningContent
			}
			if delta == "" {
				continue
			}
			if ttft < 0 {
				ttft = time.Since(start)
			}
			chunks++
			text.WriteString(delta)
		}
	}
	end := time.Now()
	if err := scanner.Err(); err != nil {
		return res, err
	}

	res.PromptTokens = int(usage.PromptTokens)
	if res.PromptTokens == 0 {
		// engines without usage: estimate by whitespace words
		res.PromptTokens = len(strings.Fields(prompt))
	}
	res.GeneratedTokens = int(usage.CompletionTokens)
	if res.GeneratedTokens == 0 {
		res.GeneratedTokens = chunks
	}
	res.Text = strings.TrimSpace(text.String())
	if ttft < 0 {
		ttft = end.Sub(start)
	}
	decodeSec := end.Sub(start).Seconds() - ttft.Seconds()
	res.TTFTMs = ttft.Milliseconds()
	res.TotalMs = end.Sub(start).Milliseconds()
	res.DecodeMs = time.Duration(decodeSec * float64(time.Second)).Milliseconds()
	if ttft.Seconds() > 0 {
		res.PrefillTokS = float64(res.PromptTokens) / ttft.Seconds()
	}
	if res.GeneratedTokens > 1 && decodeSec > 0 {
		res.DecodeTokS = float64(res.GeneratedTokens-1) / decodeSec
	}
	return res, nil
}

// benchmarkPrompt generates the benchmark prompt for one variant: a random
// run id (defeats any prefix cache), a repeated passage and a closing
// question. "" / "5k" → ~5,000 tokens ending in an essay question; "10k" →
// ~10,000 tokens ending in a science question the model answers.
func benchmarkPrompt(variant string) string {
	const sentence = "Local inference performance depends on memory bandwidth and system latency, and every token produced on a laptop crosses those two limits."
	reps := 205 // ≈ 5,000 tokens on the live engine
	question := "\nIn an essay of a few paragraphs, discuss how these two limits shape the design of local language model runtimes."
	if variant == "10k" {
		reps = 415 // ≈ 10,000 tokens on the live engine
		question = "\nUsing the context above, answer this science question in a few sentences: Why is the sky blue during the day and red at sunset?"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Benchmark run %d:\n\n", rand.Intn(1_000_000))
	for i := 0; i < reps; i++ {
		b.WriteString(sentence)
		b.WriteByte('\n')
	}
	b.WriteString(question)
	return b.String()
}

const (
	benchmarkHistoryKey   = "benchmark_history"
	benchmarkHistoryLimit = 200
)

// BenchmarkHistoryEntry is one benchmark test result persisted in the app
// database (a JSON list in the settings table).
type BenchmarkHistoryEntry struct {
	Label           string  `json:"label"`
	Model           string  `json:"model"`
	PromptTokens    int     `json:"prompt_tokens"`
	GeneratedTokens int     `json:"generated_tokens"`
	TTFTMs          int64   `json:"ttft_ms"`
	PrefillTokS     float64 `json:"prefill_tok_s"`
	DecodeTokS      float64 `json:"decode_tok_s"`
	DecodeMs        int64   `json:"decode_ms"`
	TotalMs         int64   `json:"total_ms"`
	At              int64   `json:"at"` // epoch ms when the test finished
}

// AppendBenchmarkHistory saves one test result to the history, newest first,
// capped at benchmarkHistoryLimit entries. At zero → now.
func (a API) AppendBenchmarkHistory(e BenchmarkHistoryEntry) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	if e.At == 0 {
		e.At = time.Now().UnixMilli()
	}
	history, err := a.ListBenchmarkHistory()
	if err != nil {
		return err
	}
	history = append([]BenchmarkHistoryEntry{e}, history...)
	if len(history) > benchmarkHistoryLimit {
		history = history[:benchmarkHistoryLimit]
	}
	data, err := json.Marshal(history)
	if err != nil {
		return err
	}
	return st.SetSetting(benchmarkHistoryKey, string(data))
}

// ListBenchmarkHistory returns the stored test results, newest first.
func (a API) ListBenchmarkHistory() ([]BenchmarkHistoryEntry, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	raw, err := st.GetSetting(benchmarkHistoryKey)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return []BenchmarkHistoryEntry{}, nil
	}
	history := []BenchmarkHistoryEntry{}
	if err := json.Unmarshal([]byte(raw), &history); err != nil {
		return nil, fmt.Errorf("benchmark history: %w", err)
	}
	if history == nil {
		history = []BenchmarkHistoryEntry{}
	}
	return history, nil
}

// ClearBenchmarkHistory deletes all stored test results.
func (a API) ClearBenchmarkHistory() error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetSetting(benchmarkHistoryKey, "[]")
}
