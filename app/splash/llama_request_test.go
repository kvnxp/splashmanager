package splash

import "testing"

// TestNoteLlamaLine walks the exact log lines llama.cpp emits (verified
// against a live b12902 run and a b13267 session) through the parser.
func TestNoteLlamaLine(t *testing.T) {
	pm := &ProcessManager{}
	lines := []string{
		"1.21.769.898 I slot launch_slot_: id  0 | task 3 | processing task, is_child = 0",
		"1.26.364.361 I slot print_timing: id  0 | task 3 | prompt processing, n_tokens =   4096, progress = 0.24, t =   4.59 s / 891.51 tokens per second",
		"1.39.026.567 I slot print_timing: id  0 | task 3 | prompt processing, n_tokens =  12288, progress = 0.73, t =  17.26 s / 712.07 tokens per second",
	}
	for _, l := range lines {
		pm.noteLlamaLine(l)
	}
	pm.llamaReq.mu.Lock()
	v := pm.llamaReq.v
	pm.llamaReq.mu.Unlock()
	// prefill progress lines drive the in-flight view
	if v.Task != "3" || v.Phase != "prefill" || v.Tokens != 12288 || v.Progress != 0.73 || v.TokS != 712.07 {
		t.Errorf("prefill in-flight: %+v", v)
	}
	// the prompt total is derived from tokens/progress (12288/0.73) so
	// the decode row can show context-window occupancy
	if v.PromptTokens < 16000 || v.PromptTokens > 17500 {
		t.Errorf("prompt total from progress: %d, want ≈16832", v.PromptTokens)
	}
	// the n_gen line is the only signal during generation: it moves the
	// view into the decode phase with the windowed tg_3s rate
	pm.noteLlamaLine("1.44.117.547 I slot print_timing: id  0 | task 3 | n_gen =    102, tg =  24.94 t/s, tg_3s =  25.19 t/s")
	pm.llamaReq.mu.Lock()
	v = pm.llamaReq.v
	pm.llamaReq.mu.Unlock()
	if v.Task != "3" || v.Phase != "decode" || v.Tokens != 102 || v.TokS != 25.19 || v.Progress != 0 {
		t.Errorf("decode in-flight: %+v", v)
	}
	if v.PromptTokens < 16000 || v.PromptTokens > 17500 {
		t.Errorf("prompt total lost entering decode: %d", v.PromptTokens)
	}
	// the request finishes: the timing block lands, then the in-flight
	// view clears while the Last* stats survive
	promptEvalLine := "1.50.839.113 I slot print_timing: id  0 | task 3 | prompt eval time =   26969.62 ms / 16876 tokens (    1.60 ms per token,   625.74 tokens per second)"
	pm.noteLlamaLine(promptEvalLine)
	pm.noteLlamaLine("1.50.839.115 I slot print_timing: id  0 | task 3 |        eval time =    2099.57 ms /   108 tokens (   19.62 ms per token,    50.96 tokens per second)")
	pm.noteLlamaLine("1.50.839.115 I slot print_timing: id  0 | task 3 |       total time =   29069.19 ms / 16984 tokens")
	pm.noteLlamaLine("1.50.839.115 I slot print_timing: id  0 | task 3 |    graphs reused =        106")
	pm.llamaReq.mu.Lock()
	v = pm.llamaReq.v
	pm.llamaReq.mu.Unlock()
	if v.LastPromptTokens != 16876 || v.LastPromptTokS != 625.74 {
		t.Errorf("prompt stats: %d tok @ %f", v.LastPromptTokens, v.LastPromptTokS)
	}
	if v.LastEvalTokens != 108 || v.LastEvalTokS != 50.96 {
		t.Errorf("eval stats: %d tok @ %f", v.LastEvalTokens, v.LastEvalTokS)
	}
	if v.LastTotalMs != 29069.19 || v.LastGraphsReused != 106 {
		t.Errorf("total/graphs: %f / %d", v.LastTotalMs, v.LastGraphsReused)
	}
	if v.LastAt.IsZero() {
		t.Error("last_at must be stamped")
	}
	// the total-time line closed the request: no in-flight view while idle
	if v.Phase != "" || v.Task != "" || v.Tokens != 0 || v.Progress != 0 || v.TokS != 0 || v.PromptTokens != 0 {
		t.Errorf("in-flight view must clear at finish: %+v", v)
	}
	// the "prompt eval time" line must not also match the eval regex
	if m := llamaEvalRe.FindStringSubmatch(promptEvalLine); m != nil {
		t.Errorf("prompt-eval line matched the eval regex: %v", m)
	}
	// a new task resets the in-flight view
	pm.noteLlamaLine("2.10.000.000 I slot launch_slot_: id  0 | task 4 | processing task, is_child = 0")
	pm.llamaReq.mu.Lock()
	v = pm.llamaReq.v
	pm.llamaReq.mu.Unlock()
	if v.Phase != "" || v.Task != "" || v.Progress != 0 {
		t.Errorf("new task must reset in-flight: %+v", v)
	}
	if v.LastPromptTokens != 16876 {
		t.Errorf("last-request stats must survive the reset: %d", v.LastPromptTokens)
	}
}