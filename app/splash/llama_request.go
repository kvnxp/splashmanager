package splash

import (
	"regexp"
	"strconv"
	"sync"
	"time"
)

// llama.cpp per-request metrics: llama-server's /metrics only carries
// aggregates, so the per-request timings (live prefill progress, final
// prompt/eval/total stats, graph reuse) are parsed from the engine's log
// stream — the same lines the Logs view shows. Only the llama.cpp kind is
// parsed; the hook lives in streamLogs.

// LlamaRequest is the in-flight request view plus the last finished one.
type LlamaRequest struct {
	// in-flight request (Task "" when idle)
	Task     string  `json:"task"`
	Phase    string  `json:"phase"` // "" | "prefill" | "decode"
	Tokens   int64   `json:"tokens"`
	// PromptTokens is the in-flight prompt total, derived from the
	// prefill progress lines (tokens/progress) and retained through
	// decode so the UI can show context-window occupancy
	PromptTokens int64   `json:"prompt_tokens"`
	Progress     float64 `json:"progress"` // 0..1 prefill progress
	TokS     float64 `json:"tok_s"`    // live rate (prefill tok/s, or decode tg_3s)
	// last finished request
	LastPromptTokens int64     `json:"last_prompt_tokens"`
	LastPromptTokS   float64   `json:"last_prompt_toks"`
	LastEvalTokens   int64     `json:"last_eval_tokens"`
	LastEvalTokS     float64   `json:"last_eval_toks"`
	LastTotalMs      float64   `json:"last_total_ms"`
	LastGraphsReused int64     `json:"last_graphs_reused"`
	LastAt           time.Time `json:"last_at"`
}

var (
	// 1.26.364.361 I slot print_timing: id 0 | task 3 | prompt processing,
	// n_tokens =   4096, progress = 0.24, t =   4.59 s / 891.51 tokens per second
	llamaPrefillRe = regexp.MustCompile(`prompt processing, n_tokens =\s*(\d+), progress =\s*([0-9.]+), t =\s*[0-9.]+ s / ([0-9.]+) tokens per second`)
	// prompt eval time =   26969.62 ms / 16876 tokens (    1.60 ms per token,   625.74 tokens per second)
	llamaPromptRe = regexp.MustCompile(`prompt eval time =\s*([0-9.]+) ms /\s*(\d+) tokens\s*\(\s*[0-9.]+ ms per token,\s*([0-9.]+) tokens per second\)`)
	// eval time =    2099.57 ms /   108 tokens (   19.62 ms per token,    50.96 tokens per second)
	// the pipe anchor keeps "prompt eval time" from matching here
	llamaEvalRe = regexp.MustCompile(`\|\s*eval time =\s*([0-9.]+) ms /\s*(\d+) tokens\s*\(\s*[0-9.]+ ms per token,\s*([0-9.]+) tokens per second\)`)
	// total time =   29069.19 ms / 16984 tokens
	llamaTotalRe = regexp.MustCompile(`total time =\s*([0-9.]+) ms`)
	// graphs reused =        106
	llamaGraphsRe = regexp.MustCompile(`graphs reused =\s*(\d+)`)
	// n_gen =    102, tg =  24.94 t/s, tg_3s =  25.19 t/s
	// the only log signal during generation: printed every 3 s once the
	// slot has generated 100 tokens (the /metrics predict counters only
	// move when the request finishes, so they cannot give a live rate)
	llamaGenRe = regexp.MustCompile(`n_gen =\s*(\d+), tg =\s*[0-9.]+ t/s, tg_3s =\s*([0-9.]+) t/s`)
	// launch_slot_: id  0 | task 3 | processing task
	llamaTaskRe = regexp.MustCompile(`task (\d+) \|`)
)

// llamaRequestStore holds the parsed view on the ProcessManager.
type llamaRequestStore struct {
	mu sync.Mutex
	v  LlamaRequest
}

// noteLlamaLine updates the request view from one engine log line.
func (p *ProcessManager) noteLlamaLine(line string) {
	st := &p.llamaReq
	apply := func(fn func(*LlamaRequest)) {
		st.mu.Lock()
		fn(&st.v)
		st.mu.Unlock()
	}
	if m := llamaPrefillRe.FindStringSubmatch(line); m != nil {
		tokens, _ := strconv.ParseInt(m[1], 10, 64)
		progress, _ := strconv.ParseFloat(m[2], 64)
		toks, _ := strconv.ParseFloat(m[3], 64)
		task := ""
		if tm := llamaTaskRe.FindStringSubmatch(line); tm != nil {
			task = tm[1]
		}
		var promptTotal int64
		if progress > 0.01 {
			promptTotal = int64(float64(tokens)/progress + 0.5)
		}
		apply(func(v *LlamaRequest) {
			v.Task, v.Phase, v.Tokens, v.Progress, v.TokS = task, "prefill", tokens, progress, toks
			if promptTotal > 0 {
				v.PromptTokens = promptTotal
			}
		})
		return
	}
	if m := llamaPromptRe.FindStringSubmatch(line); m != nil {
		apply(func(v *LlamaRequest) {
			v.LastPromptTokens, _ = strconv.ParseInt(m[2], 10, 64)
			v.LastPromptTokS, _ = strconv.ParseFloat(m[3], 64)
		})
		return
	}
	if m := llamaEvalRe.FindStringSubmatch(line); m != nil {
		apply(func(v *LlamaRequest) {
			v.LastEvalTokens, _ = strconv.ParseInt(m[2], 10, 64)
			v.LastEvalTokS, _ = strconv.ParseFloat(m[3], 64)
		})
		return
	}
	if m := llamaTotalRe.FindStringSubmatch(line); m != nil {
		ms, _ := strconv.ParseFloat(m[1], 64)
		apply(func(v *LlamaRequest) {
			v.LastTotalMs = ms
			v.LastAt = time.Now()
			// the request is done: drop the in-flight view (the Last*
			// fields keep the finished request's numbers)
			v.Task, v.Phase, v.Tokens, v.Progress, v.TokS, v.PromptTokens = "", "", 0, 0, 0, 0
		})
		return
	}
	if m := llamaGraphsRe.FindStringSubmatch(line); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		apply(func(v *LlamaRequest) { v.LastGraphsReused = n })
		return
	}
	if m := llamaGenRe.FindStringSubmatch(line); m != nil {
		tokens, _ := strconv.ParseInt(m[1], 10, 64)
		tg3s, _ := strconv.ParseFloat(m[2], 64)
		task := ""
		if tm := llamaTaskRe.FindStringSubmatch(line); tm != nil {
			task = tm[1]
		}
		apply(func(v *LlamaRequest) {
			v.Task, v.Phase, v.Tokens, v.Progress, v.TokS = task, "decode", tokens, 0, tg3s
		})
		return
	}
	// a new task taking the slot resets the in-flight view
	if llamaTaskRe.FindStringSubmatch(line) != nil && (regexp.MustCompile(`launch_slot_|processing task`).MatchString(line)) {
		apply(func(v *LlamaRequest) {
			v.Task, v.Phase, v.Tokens, v.Progress, v.TokS, v.PromptTokens = "", "", 0, 0, 0, 0
		})
	}
}

// LlamaRequestMetrics returns the parsed per-request view (in-flight
// prefill + last finished request). Zero struct when nothing parsed yet.
func (a API) LlamaRequestMetrics() LlamaRequest {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return LlamaRequest{}
	}
	pm.llamaReq.mu.Lock()
	defer pm.llamaReq.mu.Unlock()
	return pm.llamaReq.v
}
