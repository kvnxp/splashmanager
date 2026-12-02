package splash

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Test prompt: one short chat completion against the served model — a
// smoke test for drafts, vision, flags and settings without leaving the
// app. The request rides the engine's own OpenAI surface with the mapped
// model id (splash: local/<id>, mlx-serve: the dir basename, llama.cpp:
// the alias), temperature 0.7 and a small token cap.

// TestResult is one test-prompt round trip.
type TestResult struct {
	Model  string  `json:"model"` // the engine-side model id used
	Text   string  `json:"text"`
	Tokens int     `json:"tokens"` // completion tokens (usage when reported)
	Ms     int64   `json:"ms"`     // wall time
	TokS   float64 `json:"tok_s"`
}

// TestPrompt sends one user message to the served model.
func (a API) TestPrompt(prompt string) (TestResult, error) {
	var res TestResult
	a.svc.mu.RLock()
	model := a.svc.model
	client := a.svc.client
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if model == "" {
		return res, fmt.Errorf("no model served — load one first")
	}
	engineID := a.svc.EngineModelID(model)
	if engineID == "" {
		engineID = "local/" + model // splash namespace is the fallback
	}
	res.Model = engineID
	if strings.TrimSpace(prompt) == "" {
		prompt = "Explain why the sky is blue in one sentence."
	}
	payload := map[string]any{
		"model":       engineID,
		"messages":    []map[string]string{{"role": "user", "content": prompt}},
		"max_tokens":  64,
		"temperature": 0.7,
		"stream":      false,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	start := time.Now()
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			CompletionTokens int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := client.doLong(ctx, "POST", "/v1/chat/completions", payload, &r, 70*time.Second); err != nil {
		return res, err
	}
	if len(r.Choices) > 0 {
		res.Text = strings.TrimSpace(r.Choices[0].Message.Content)
	}
	res.Tokens = int(r.Usage.CompletionTokens)
	if res.Tokens == 0 && res.Text != "" {
		// engines without usage: estimate by whitespace chunks
		res.Tokens = len(strings.Fields(res.Text))
	}
	// sub-millisecond round trips (local test engines) still show a rate
	elapsed := time.Since(start)
	res.Ms = elapsed.Milliseconds()
	if elapsed.Seconds() > 0 {
		res.TokS = float64(res.Tokens) / elapsed.Seconds()
	}
	_ = pm
	return res, nil
}
