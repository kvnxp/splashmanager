package splash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEngineKinds(t *testing.T) {
	if got := EngineKinds(); len(got) != 3 || got[0] != EngineSplash || got[1] != EngineMLXServe || got[2] != EngineLlamaCpp {
		t.Fatalf("kinds: %+v", got)
	}
	if EngineSplash.Label() != "Splash" || EngineMLXServe.Label() != "MLX-serve" {
		t.Fatalf("labels: %q %q", EngineSplash.Label(), EngineMLXServe.Label())
	}
	if !EngineSplash.Valid() || !EngineMLXServe.Valid() || EngineKindFrom("nope") != EngineSplash {
		t.Fatalf("validity: %v %v %v", EngineSplash.Valid(), EngineMLXServe.Valid(), EngineKindFrom("nope"))
	}
}

func TestLaunchEngineMLXServe(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := launchEngine(EngineMLXServe, bin, "qwen3.6", "/models/qwen3.6", "mlx", map[string]any{
		"max_context":          "32768",
		"idle_release":         "3600",
		"draft_path":           "/drafts/dflash2",
		"kv_quant":             "8",
		"kv_attn_mode":         "fused",
		"gguf_engine":          "llama",
		"model_type":           "llm",
		"os_reserve_gib":       "2",
		"skip_mem_preflight":   "on",
		"wired_margin_gib":     "16",
		"max_resident_mem":     "24GB",
		"warmup":               "full",
		"prefill_chunk":        "2048",
		"timeout":              "0",
		"log_level":            "debug",
		"max_resident_models":  "2",
		"prefix_cache_entries": "64",
	}, map[string]string{"max_tokens": "512"}, 8123, false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Kind != EngineMLXServe || plan.Bin != bin {
		t.Fatalf("plan: %+v", plan)
	}
	joined := strings.Join(plan.Args, " ")
	for _, want := range []string{
		"serve --host 127.0.0.1 --port 8123 --metrics --max-tokens 512 --ctx-size 32768",
		"--idle-evict-secs 3600",
		"--drafter /drafts/dflash2",
		"--kv-quant 8 --kv-attn-mode fused",
		"--no-vision",
		"--os-reserve-gib 2",
		"--skip-mem-preflight",
		"--skip-mem-preflight",
		"--wired-margin-gib 16",
		"--max-resident-mem 24GB",
		"--warmup-full",
		"--prefill-chunk 2048",
		"--timeout 0",
		"--log-level debug",
		"--max-resident-models 2",
		"--prefix-cache-entries 64",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}
	// the gguf engine selector is meaningless for safetensors — never passed
	if strings.Contains(joined, "--engine") {
		t.Errorf("gguf_engine must not map for an MLX model: %q", joined)
	}
	// the model dir is NOT passed: mlx-serve discovers models as siblings of
	// a --model-dir parent, so a model dir discovers nothing — the model
	// loads by path via /v1/load-model after the server listens
	if strings.Contains(joined, "--model-dir") {
		t.Errorf("headless launch must not pass --model-dir: %q", joined)
	}
	if !strings.Contains(plan.Env[0], "DYLD_LIBRARY_PATH="+filepath.Join(filepath.Dir(bin), "lib")) {
		t.Fatalf("env: %v", plan.Env)
	}
}

func TestLaunchEngineMLXServeGGUF(t *testing.T) {
	// a GGUF runs on the embedded llama.cpp: its KV quant is a separate
	// flag (--llama-kv-quant), and the MLX-only attention path never rides
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	plan := launchMLXServe(bin, "/models/gg", "gguf", map[string]any{
		"kv_quant":    "8",
		"gguf_engine": "llama",
	}, nil, 8000)
	joined := strings.Join(plan.Args, " ")
	for _, want := range []string{"--llama-kv-quant q8", "--engine llama"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}
	for _, banned := range []string{"--kv-quant ", "--kv-attn-mode"} {
		if strings.Contains(joined, banned) {
			t.Errorf("gguf must not carry the MLX KV flags (%s): %q", banned, joined)
		}
	}
}

func TestLaunchEngineMLXServeDefaultsOmit(t *testing.T) {
	// unset/defaults map to no flag: idle off, auto engine selector, no
	// quantization, no drafter
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	plan := launchMLXServe(bin, "/models/x", "mlx", map[string]any{
		"idle_release": "off",
	}, nil, 8000)
	joined := strings.Join(plan.Args, " ")
	for _, banned := range []string{"--idle-evict-secs", "--drafter", "--kv-quant", "--kv-attn-mode", "--engine", "--embedding-max-length", "--no-vision", "--ctx-size", "--os-reserve-gib", "--skip-mem-preflight", "--max-resident-mem", "--wired-margin-gib", "--warmup-full", "--no-warmup-eager", "--prefill-chunk", "--timeout", "--log-level", "--max-resident-models", "--prefix-cache-entries"} {
		if strings.Contains(joined, banned) {
			t.Errorf("default must omit %s: %q", banned, joined)
		}
	}
	// the attention path never rides without a quant mode
	plan = launchMLXServe(bin, "/models/x", "mlx", map[string]any{"kv_attn_mode": "fused"}, nil, 8000)
	if strings.Contains(strings.Join(plan.Args, " "), "--kv-attn-mode") {
		t.Fatalf("kv-attn-mode without kv-quant must be dropped: %v", plan.Args)
	}
}

func TestEngineMetricsParse(t *testing.T) {
	// the live /metrics.json shape (docs/mlx-serve.md example)
	var m EngineMetrics
	sample := `{"counters":{"prompt_tokens_total":77,"prefill_tokens_total":77,"prefix_cache_tokens_total":0,` +
		`"generation_tokens_total":1947,"requests_success_total":1,"requests_failed_total":0,` +
		`"requests_cancelled_total":0,"requests_rejected_total":0,"prefix_cache_queries_total":1,` +
		`"prefix_cache_hits_total":0},` +
		`"gauges":{"requests_running":0,"requests_waiting":0,"gpu_utilization_pct":13,"memory_mb":1721,` +
		`"generation_tokens_live":1947,"weights_live_bytes":12041000128,"live_kv_bytes":0,` +
		`"hot_cache_bytes":0,"mlx_cache_bytes":0,"requests_prefilling":0,"batched_group_size":0},` +
		`"histograms":{"time_to_first_token_seconds":{"count":1,"sum":0.007176166},` +
		`"e2e_request_latency_seconds":{"count":1,"sum":28.026},` +
		`"decode_time_seconds":{"count":1,"sum":42.5},` +
		`"prefill_time_seconds":{"count":1,"sum":0.03}}}`
	if err := json.Unmarshal([]byte(sample), &m); err != nil {
		t.Fatal(err)
	}
	if m.Counters.GenerationTokensTotal != 1947 || m.Gauges.GPUUtilizationPct != 13 || m.Gauges.MemoryMB != 1721 {
		t.Fatalf("counters/gauges: %+v", m)
	}
	if m.Gauges.WeightsLiveBytes != 12041000128 {
		t.Fatalf("weights bytes: %v", m.Gauges.WeightsLiveBytes)
	}
	if m.Histograms.TTFT.Sum != 0.007176166 || m.Histograms.Decode.Sum != 42.5 {
		t.Fatalf("histograms: %+v", m.Histograms)
	}
}

func TestLaunchEngineSplashKeepsLauncher(t *testing.T) {
	// the Splash kind still resolves through the runtime launcher
	plan, err := launchEngine(EngineSplash, filepath.Join(t.TempDir(), "missing"), "m", "/models/x", "mlx", nil, nil, 8000, false)
	if err == nil {
		t.Fatalf("expected the missing runtime to fail the splash launch: %+v", plan)
	}
}

func TestLaunchMLXServeModelType(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// a pure LLM runs without the vision encoder
	plan := launchMLXServe(bin, "/models/x", "mlx", map[string]any{"model_type": "llm"}, nil, 8000)
	if got := strings.Join(plan.Args, " "); !strings.Contains(got, "--no-vision") {
		t.Fatalf("llm tag should add --no-vision: %q", got)
	}
	// a VLM keeps vision on (no flag)
	plan = launchMLXServe(bin, "/models/x", "mlx", map[string]any{"model_type": "vlm"}, nil, 8000)
	if got := strings.Join(plan.Args, " "); strings.Contains(got, "--no-vision") {
		t.Fatalf("vlm tag must not add --no-vision: %q", got)
	}
	// no tag → default behavior, no flag
	plan = launchMLXServe(bin, "/models/x", "mlx", map[string]any{}, nil, 8000)
	if got := strings.Join(plan.Args, " "); strings.Contains(got, "--no-vision") {
		t.Fatalf("empty tag must not add --no-vision: %q", got)
	}
}
