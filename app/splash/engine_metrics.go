package splash

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// llama.cpp metrics: llama-server runs with --metrics and serves a
// Prometheus text exposition at /metrics on the same port the app already
// talks to — the polling base the relay proxies, so no extra scrape target.
// The series names below are llama.cpp's llamacpp:* counters and gauges,
// verified against llama-b12902 (older builds named them llama:*).

// LlamaMetrics is the subset of llama-server's /metrics the dashboard
// shows. Values stay float64 — Prometheus counters and gauges are floats.
type LlamaMetrics struct {
	PromptTokensTotal       float64 `json:"prompt_tokens_total"`
	PromptTokensCachedTotal float64 `json:"prompt_tokens_cached_total"`
	PromptSecondsTotal      float64 `json:"prompt_seconds_total"`
	PredictedTokensTotal    float64 `json:"predicted_tokens_total"`
	PredictedSecondsTotal   float64 `json:"predicted_seconds_total"`
	DecodeStepsTotal        float64 `json:"decode_steps_total"`
	TokensMax               float64 `json:"tokens_max"`
	RequestsProcessing      float64 `json:"requests_processing"`
	RequestsDeferred        float64 `json:"requests_deferred"`
	BusySlotsPerDecode      float64 `json:"busy_slots_per_decode"`
	SpecDraftTokensTotal    float64 `json:"spec_draft_tokens_total"`
	SpecAcceptedTokensTotal float64 `json:"spec_accepted_tokens_total"`
	ResidentMB              float64 `json:"resident_mb"`
}

// parseProm reads a Prometheus text exposition into a flat map of bare
// series name → last value. Help/type comments are skipped, labeled series
// (histogram buckets, per-position spec decode) collapse onto their bare
// name, optional timestamps are ignored, and NaN/Inf values are dropped.
func parseProm(text string) map[string]float64 {
	out := map[string]float64{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, rest, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if i := strings.IndexByte(name, '{'); i >= 0 {
			name = name[:i]
		}
		val, _, _ := strings.Cut(rest, " ")
		v, err := strconv.ParseFloat(val, 64)
		if err != nil {
			continue
		}
		if v != v || v*0 != 0 { // NaN or ±Inf
			continue
		}
		out[name] = v
	}
	return out
}

// llamaMetricsFrom maps the known llamacpp:* series onto LlamaMetrics;
// series the build does not emit stay zero (the dashboard hides them).
func llamaMetricsFrom(series map[string]float64) LlamaMetrics {
	g := func(name string) float64 { return series["llamacpp:"+name] }
	return LlamaMetrics{
		PromptTokensTotal:       g("prompt_tokens_total"),
		PromptTokensCachedTotal: g("prompt_tokens_cached_total"),
		PromptSecondsTotal:      g("prompt_seconds_total"),
		PredictedTokensTotal:    g("tokens_predicted_total"),
		PredictedSecondsTotal:   g("tokens_predicted_seconds_total"),
		DecodeStepsTotal:        g("n_decode_total"),
		TokensMax:               g("n_tokens_max"),
		RequestsProcessing:      g("requests_processing"),
		RequestsDeferred:        g("requests_deferred"),
		BusySlotsPerDecode:      g("n_busy_slots_per_decode"),
		SpecDraftTokensTotal:    g("spec_decode_num_draft_tokens_total"),
		SpecAcceptedTokensTotal: g("spec_decode_num_accepted_tokens_total"),
		ResidentMB:              0,
	}
}

// LlamaMetrics fetches llama-server's /metrics (Prometheus text) and maps
// it to LlamaMetrics — meaningful for llama.cpp only (always enabled via
// --metrics). Errors when nothing runs or the engine is not llama.cpp; the
// frontend only polls this view for llama-cpp.
func (a API) LlamaMetrics() (LlamaMetrics, error) {
	var m LlamaMetrics
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return m, fmt.Errorf("no engine running")
	}
	pm.mu.Lock()
	isLC := pm.curKind == EngineLlamaCpp
	pm.mu.Unlock()
	if !isLC {
		return m, fmt.Errorf("engine is not llama.cpp")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := a.svc.client.doRaw(ctx, "/metrics")
	if err != nil {
		return m, err
	}
	m = llamaMetricsFrom(parseProm(string(raw)))
	m.ResidentMB = engineResidentMB(a.svc)
	return m, nil
}

// engineResidentMB reads the running engine's resident memory via ps
// (macOS has no /proc); 0 when unavailable. The persisted engine_pid is
// the llama-server binary itself for the llama.cpp kind.
func engineResidentMB(s *Service) float64 {
	s.mu.RLock()
	st := s.st
	s.mu.RUnlock()
	if st == nil {
		return 0
	}
	pidStr, _ := st.GetSetting("engine_pid")
	pid, err := strconv.Atoi(pidStr)
	if err != nil || pid <= 0 {
		return 0
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	kib, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return kib / 1024
}
