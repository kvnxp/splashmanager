package splash

import "testing"

// TestNoteLlamaLine walks the exact log lines llama.cpp emits (verified
// against a live b12902 run) through the parser.
func TestNoteLlamaLine(t *testing.T) {
	pm := &ProcessManager{}
	lines := []string{
		"1.21.769.898 I slot launch_slot_: id  0 | task 3 | processing task, is_child = 0",
		"1.26.364.361 I slot print_timing: id  0 | task 3 | prompt processing, n_tokens =   4096, progress = 0.24, t =   4.59 s / 891.51 tokens per second",
		"1.39.026.567 I slot print_timing: id  0 | task 3 | prompt processing, n_tokens =  12288, progress = 0.73, t =  17.26 s / 712.07 tokens per second",
		"1.50.839.113 I slot print_timing: id  0 | task 3 | prompt eval time =   26969.62 ms / 16876 tokens (    1.60 ms per token,   625.74 tokens per second)",
		"1.50.839.115 I slot print_timing: id  0 | task 3 |        eval time =    2099.57 ms /   108 tokens (   19.62 ms per token,    50.96 tokens per second)",
		"1.50.839.115 I slot print_timing: id  0 | task 3 |       total time =   29069.19 ms / 16984 tokens",
		"1.50.839.115 I slot print_timing: id  0 | task 3 |    graphs reused =        106",
	}
	for _, l := range lines {
		pm.noteLlamaLine(l)
	}
	pm.llamaReq.mu.Lock()
	v := pm.llamaReq.v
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
	// the final prompt-eval line closed the prefill: phase moves to decode
	// while the last-seen prefill numbers stay for the summary cards
	if v.Phase != "decode" {
		t.Errorf("phase after prompt eval: %q, want decode", v.Phase)
	}
	if v.Progress != 0.73 || v.TokS != 712.07 {
		t.Errorf("last prefill numbers: %+v", v)
	}
	// the "prompt eval time" line must not also match the eval regex
	if m := llamaEvalRe.FindStringSubmatch(lines[3]); m != nil {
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
