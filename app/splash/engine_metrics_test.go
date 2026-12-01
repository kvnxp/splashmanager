package splash

import (
	"math"
	"testing"
)

func TestParseProm(t *testing.T) {
	text := `# HELP llamacpp:prompt_tokens_total Count of prompt tokens processed.
# TYPE llamacpp:prompt_tokens_total counter
llamacpp:prompt_tokens_total 42
# TYPE llamacpp:requests_processing gauge
llamacpp:requests_processing 1
# labeled series collapse onto the bare name; last value wins
llamacpp:spec_decode_num_accepted_tokens_per_pos_total{position="0"} 3
llamacpp:spec_decode_num_accepted_tokens_per_pos_total{position="1"} 5
llamacpp:prompt_tokens_seconds NaN
llamacpp:bad_val not-a-number
llamacpp:gaussian +Inf
llamacpp:with_timestamp 7 1700000000000
   # indented comment
`
	got := parseProm(text)
	if got["llamacpp:prompt_tokens_total"] != 42 {
		t.Errorf("prompt_tokens_total = %v, want 42", got["llamacpp:prompt_tokens_total"])
	}
	if got["llamacpp:requests_processing"] != 1 {
		t.Errorf("requests_processing = %v, want 1", got["llamacpp:requests_processing"])
	}
	if got["llamacpp:spec_decode_num_accepted_tokens_per_pos_total"] != 5 {
		t.Errorf("labeled series last value = %v, want 5", got["llamacpp:spec_decode_num_accepted_tokens_per_pos_total"])
	}
	if got["llamacpp:with_timestamp"] != 7 {
		t.Errorf("with_timestamp = %v, want 7 (timestamp ignored)", got["llamacpp:with_timestamp"])
	}
	for _, name := range []string{"llamacpp:prompt_tokens_seconds", "llamacpp:bad_val", "llamacpp:gaussian"} {
		if v, ok := got[name]; ok {
			t.Errorf("%s present (%v), want dropped", name, v)
		}
	}
	if math.IsNaN(got["llamacpp:prompt_tokens_total"]) {
		t.Error("NaN leaked through")
	}
}

func TestLlamaMetricsFrom(t *testing.T) {
	series := map[string]float64{
		"llamacpp:prompt_tokens_total":                   120,
		"llamacpp:prompt_tokens_cached_total":            80,
		"llamacpp:prompt_seconds_total":                  2.4,
		"llamacpp:tokens_predicted_total":                60,
		"llamacpp:tokens_predicted_seconds_total":        3.0,
		"llamacpp:n_decode_total":                        12,
		"llamacpp:n_tokens_max":                          2048,
		"llamacpp:requests_processing":                   1,
		"llamacpp:requests_deferred":                     0,
		"llamacpp:n_busy_slots_per_decode":               1,
		"llamacpp:spec_decode_num_draft_tokens_total":    16,
		"llamacpp:spec_decode_num_accepted_tokens_total": 10,
	}
	m := llamaMetricsFrom(series)
	if m.PromptTokensTotal != 120 || m.PromptTokensCachedTotal != 80 {
		t.Errorf("prompt totals = %v/%v, want 120/80", m.PromptTokensTotal, m.PromptTokensCachedTotal)
	}
	if m.PredictedTokensTotal != 60 || m.PredictedSecondsTotal != 3.0 {
		t.Errorf("predicted = %v/%v, want 60/3.0", m.PredictedTokensTotal, m.PredictedSecondsTotal)
	}
	if m.DecodeStepsTotal != 12 || m.TokensMax != 2048 {
		t.Errorf("decode/steps max = %v/%v, want 12/2048", m.DecodeStepsTotal, m.TokensMax)
	}
	if m.RequestsProcessing != 1 || m.BusySlotsPerDecode != 1 {
		t.Errorf("requests/slots = %v/%v, want 1/1", m.RequestsProcessing, m.BusySlotsPerDecode)
	}
	if m.SpecDraftTokensTotal != 16 || m.SpecAcceptedTokensTotal != 10 {
		t.Errorf("spec decode = %v/%v, want 16/10", m.SpecDraftTokensTotal, m.SpecAcceptedTokensTotal)
	}
	// absent series stay zero — the dashboard hides them
	if m.ResidentMB != 0 {
		t.Errorf("ResidentMB = %v, want 0 (set by the caller)", m.ResidentMB)
	}
}
