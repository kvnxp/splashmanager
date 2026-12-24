package splash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestStatusDecodesSchemaV8 pins the struct against the engine's
// schema_version 8 /status payload (a reduced copy of a real capture).
func TestStatusDecodesSchemaV8(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "status_v8.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s Status
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal("decode failed:", err)
	}
	if !s.Ready || s.ThermalState != "nominal" || s.MemoryPressure != "normal" {
		t.Errorf("top: ready=%v thermal=%q pressure=%q", s.Ready, s.ThermalState, s.MemoryPressure)
	}
	if s.Metrics.DecodeTokensPerSecond == nil || *s.Metrics.DecodeTokensPerSecond != 49.48 {
		t.Errorf("decode tok/s: %v", s.Metrics.DecodeTokensPerSecond)
	}
	if s.Metrics.PrefillTokensPerSecond == nil || *s.Metrics.PrefillTokensPerSecond != 523.62 {
		t.Errorf("prefill tok/s: %v", s.Metrics.PrefillTokensPerSecond)
	}
	if s.Metrics.TTFTMS == nil || s.Metrics.TTFTMS.P50 == nil || *s.Metrics.TTFTMS.P50 != 372.16 {
		t.Errorf("ttft_ms p50: %+v", s.Metrics.TTFTMS)
	}
	if s.Metrics.ItlMS == nil || *s.Metrics.ItlMS.P50 != 21.47 {
		t.Errorf("itl_ms p50: %+v", s.Metrics.ItlMS)
	}
	if s.Metrics.DraftAcceptanceRate == nil || *s.Metrics.DraftAcceptanceRate != 0.398 {
		t.Errorf("draft acceptance: %v", s.Metrics.DraftAcceptanceRate)
	}
	if s.Scheduler.Queued != 1 || s.Scheduler.Decoding != 1 || s.Admission.Waiting != 1 {
		t.Errorf("queue: %+v admission=%v", s.Scheduler, s.Admission.Waiting)
	}
	if s.KV.PagesAllocated != 1152 || s.KV.PagesActive != 12 || s.KV.AllocatedBytes != 968884224 {
		t.Errorf("kv: %+v", s.KV)
	}
	if s.Cache.HitRate == nil || *s.Cache.HitRate != 0.5 || s.Cache.ReusedTokens != 61728 {
		t.Errorf("cache: %+v", s.Cache)
	}
	if s.AneFfn == nil || s.AneFfn.State != "split" || s.AneFfn.Share != 0.5128205128 || s.AneFfn.AneMS != 91317.14954 || s.AneFfn.Evaluations != 1479 || s.AneFfn.SplitCommands != 16 || s.AneFfn.Reruns != 0 {
		t.Errorf("ane_ffn: %+v", s.AneFfn)
	}
	if s.MemoryGovernor.HeadroomBytes != 6614892032 {
		t.Errorf("headroom: %v", s.MemoryGovernor.HeadroomBytes)
	}
	if s.Loop.TickHostMS == nil || *s.Loop.TickHostMS.P99 != 16.384 {
		t.Errorf("tick p99: %+v", s.Loop.TickHostMS)
	}
	if s.Instance.Model != "local/demo-model" || s.Instance.StartedAt != 1795894103.77 {
		t.Errorf("instance: %+v", s.Instance)
	}
	if len(s.ActiveRequests) != 2 || s.ActiveRequests[0].Phase != "decode" || s.ActiveRequests[1].Phase != "prefill" {
		t.Errorf("active: %+v", s.ActiveRequests)
	}
	// the engine sends priority as text — a regression here breaks the
	// whole /status decode while a generation is running
	if s.ActiveRequests[1].Priority != "normal" {
		t.Errorf("priority: %q", s.ActiveRequests[1].Priority)
	}
	if s.ActiveRequests[0].MaxNewTokens == nil || *s.ActiveRequests[0].MaxNewTokens != 32000 {
		t.Errorf("max_new_tokens: %v", s.ActiveRequests[0].MaxNewTokens)
	}
	if s.Latency.HTTPTTFT == nil || s.Latency.HTTPTTFT.Count != 4 || s.Latency.HTTPTTFT.Sum != 61.85 {
		t.Errorf("http_ttft histogram: %+v", s.Latency.HTTPTTFT)
	}
	if s.Weights.Released || s.Transport.Pending != 2 {
		t.Errorf("weights/transport: %+v %+v", s.Weights, s.Transport)
	}
	if s.KV.ActiveBytes != 1349517312 || s.KV.Window.SlimPages != 1621 {
		t.Errorf("kv: %+v", s.KV)
	}
	if s.Metrics.CurrentDecodeBatch == nil || s.Metrics.CurrentDecodeBatch.WallMS != 76.18 {
		t.Errorf("current decode batch: %+v", s.Metrics.CurrentDecodeBatch)
	}
	if s.Metrics.CurrentPrefillBatch == nil || s.Metrics.CurrentPrefillBatch.TokensPerSecond != 120.06 {
		t.Errorf("current prefill batch: %+v", s.Metrics.CurrentPrefillBatch)
	}
	// "prefill_ms" is a bare number in the payload — named fields must
	// skip it without failing the decode
	if s.Metrics.DecodeGapCauses.SSDRead.Gaps != 3 || s.Metrics.DecodeGapCauses.Other.MS != 4 {
		t.Errorf("gap causes: %+v", s.Metrics.DecodeGapCauses)
	}
	if s.ModelTiming.Decode.LastWallMS != 70.99 {
		t.Errorf("model timing: %+v", s.ModelTiming)
	}
	mp := s.MemoryPlan
	if mp.Device.DeviceName != "Apple M1 Max" || mp.Device.GPUCoreCount != 32 || mp.Model.MaximumContextTokens != 1010000 || mp.Budget.ContextBounds.Bound != "memory" {
		t.Errorf("memory plan: %+v", mp)
	}
	if s.Identity.Cache.DType == "" || s.Identity.KV.Format != "int8" || len(s.InputModalities) != 3 {
		t.Errorf("identity/modalities: %+v %v", s.Identity, s.InputModalities)
	}
	if s.HTTP.Connections.Active != 2 {
		t.Errorf("http: %+v", s.HTTP)
	}
}

func TestStatusReasoningEffort(t *testing.T) {
	var s Status
	if err := json.Unmarshal([]byte(`{"reasoning_switch":true,"reasoning_effort":"high"}`), &s); err != nil {
		t.Fatal(err)
	}
	if !s.ReasoningSwitch || s.ReasoningEffort == nil || *s.ReasoningEffort != "high" {
		t.Fatalf("reasoning: switch=%v effort=%v", s.ReasoningSwitch, s.ReasoningEffort)
	}
	var bare Status
	if err := json.Unmarshal([]byte(`{"reasoning_switch":false,"reasoning_effort":null}`), &bare); err != nil {
		t.Fatal(err)
	}
	if bare.ReasoningSwitch || bare.ReasoningEffort != nil {
		t.Fatalf("null effort must stay nil: switch=%v effort=%v", bare.ReasoningSwitch, bare.ReasoningEffort)
	}
}
