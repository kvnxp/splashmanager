package splash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"splashmanager/store"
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
	draft := filepath.Join(t.TempDir(), "dflash2")
	if err := os.MkdirAll(draft, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := launchEngine(EngineMLXServe, bin, "qwen3.6", "/models/qwen3.6", "mlx", map[string]any{
		"max_context":          "32768",
		"idle_release":         "3600",
		"draft_path":           draft,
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
		"ple_gpu":              "on",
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
		"--drafter " + draft,
		"--kv-quant 8 --kv-attn-mode fused",
		"--no-vision",
		"--os-reserve-gib 2",
		"--skip-mem-preflight",
		"--skip-mem-preflight",
		"--wired-margin-gib 16",
		"--max-resident-mem 24GB",
		"--warmup-full",
		"--prefill-chunk 2048",
		"--ple-gpu",
		"--timeout 0",
		"--log-level debug",
		"--max-resident-models 2",
		"--prefix-cache-entries 64",
		"--prefix-cache-disk 4GB",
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

func TestLaunchEngineMLXServeANEOptions(t *testing.T) {
	plan := launchMLXServe(filepath.Join(t.TempDir(), "mlx-serve"), "/models/m", "mlx",
		map[string]any{
			"ane_mlx":     "on",
			"ane_prefill": "on",
			"ane_slots":   "2",
			"ane_image":   "on",
			"ane_video":   "on",
			"ane_audio":   "on",
			"ane_split":   "0.5",
		}, nil, 8000)
	joined := strings.Join(plan.Args, " ")
	for _, want := range []string{"--ane", "--ane-prefill", "--ane-slots 2", "--ane-image", "--ane-video", "--ane-audio", "--ane-split 0.5"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}
}

func TestLaunchEngineMLXServeMLXGGUF(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	plan := launchMLXServe(bin, "/models/qwen4", "gguf", map[string]any{
		"mlx_gguf": "on",
	}, nil, 8000)
	if !strings.Contains(strings.Join(plan.Args, " "), "--mlx-gguf") {
		t.Fatalf("mlx GGUF route missing --mlx-gguf: %v", plan.Args)
	}
}

func TestLaunchEngineMLXServeMLXGGUFOff(t *testing.T) {
	plan := launchMLXServe(filepath.Join(t.TempDir(), "mlx-serve"), "/models/qwen4", "gguf",
		map[string]any{"mlx_gguf": "off"}, nil, 8000)
	if strings.Contains(strings.Join(plan.Args, " "), "--mlx-gguf") {
		t.Fatalf("mlx GGUF off must omit --mlx-gguf: %v", plan.Args)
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

func TestLaunchEngineMLXServeMLXGGUFRejectsSafetensors(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	plan := launchMLXServe(bin, "/models/qwen4", "mlx", map[string]any{
		"mlx_gguf": "on",
	}, nil, 8000)
	if strings.Contains(strings.Join(plan.Args, " "), "--mlx-gguf") {
		t.Fatalf("mlx GGUF route must not apply to safetensors: %v", plan.Args)
	}
}

func TestLaunchEngineMLXServeDefaultsOmit(t *testing.T) {
	// unset/defaults map to no flag: idle off, auto engine selector, no
	// quantization, no drafter
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	plan := launchMLXServe(bin, "/models/x", "mlx", map[string]any{
		"idle_release": "off",
	}, map[string]string{
		"prefill_chunk": "4096",
		"ple_gpu":       "on",
	}, 8000)
	joined := strings.Join(plan.Args, " ")
	for _, banned := range []string{"--idle-evict-secs", "--drafter", "--kv-quant", "--kv-attn-mode", "--engine", "--embedding-max-length", "--no-vision", "--ctx-size", "--os-reserve-gib", "--skip-mem-preflight", "--max-resident-mem", "--wired-margin-gib", "--warmup-full", "--no-warmup-eager", "--prefill-chunk", "--ple-gpu", "--timeout", "--log-level", "--max-resident-models", "--prefix-cache-entries", "--prefix-cache-mem"} {
		if strings.Contains(joined, banned) {
			t.Errorf("default must omit %s: %q", banned, joined)
		}
	}
	// the attention path never rides without a quant mode
	plan = launchMLXServe(bin, "/models/x", "mlx", map[string]any{"kv_attn_mode": "fused"}, nil, 8000)
	if strings.Contains(strings.Join(plan.Args, " "), "--kv-attn-mode") {
		t.Fatalf("kv-attn-mode without kv-quant must be dropped: %v", plan.Args)
	}
	// the SSD prefix-cache tier is default-on (4GB — mlx-serve rejects
	// the single-letter "4G") so prefixes survive restarts; an explicit
	// off/0 drops the flag entirely
	if joined := strings.Join(plan.Args, " "); !strings.Contains(joined, "--prefix-cache-disk 4GB") {
		t.Errorf("default must enable the SSD tier: %q", joined)
	}
	plan = launchMLXServe(bin, "/models/x", "mlx", map[string]any{"prefix_cache_disk": "off"}, nil, 8000)
	if strings.Contains(strings.Join(plan.Args, " "), "--prefix-cache-disk") {
		t.Errorf("prefix_cache_disk=off must omit the flag: %v", plan.Args)
	}
	plan = launchMLXServe(bin, "/models/x", "mlx", map[string]any{"prefix_cache_disk": "8G"}, nil, 8000)
	if joined := strings.Join(plan.Args, " "); !strings.Contains(joined, "--prefix-cache-disk 8GB") {
		t.Errorf("explicit size must ride normalized: %q", joined)
	}
	plan = launchMLXServe(bin, "/models/x", "mlx", nil, map[string]string{"shutdown_persist_secs": "120"}, 8000)
	if joined := strings.Join(plan.Args, " "); !strings.Contains(joined, "--shutdown-persist-secs 120") {
		t.Errorf("shutdown_persist_secs must map: %q", joined)
	}
}

func TestLaunchMLXServeSizeNormalization(t *testing.T) {
	// mlx-serve accepts only <n>{KB,MB,GB} integer sizes (plus 0/off/auto
	// sentinels); stored values speak the UI/Splash dialect ("24G",
	// "4096M", bare bytes) and must be translated at launch
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	flagValue := func(args []string, flag string) string {
		for i, a := range args {
			if a == flag && i+1 < len(args) {
				return args[i+1]
			}
		}
		return ""
	}
	cases := []struct {
		key, in, flag, want string
	}{
		{"prefix_cache_disk", "8G", "--prefix-cache-disk", "8GB"},
		{"prefix_cache_disk", "2500M", "--prefix-cache-disk", "2500MB"},
		{"prefix_cache_disk", "1.5G", "--prefix-cache-disk", "1536MB"},
		{"prefix_cache_disk", "2T", "--prefix-cache-disk", "2048GB"},
		{"prefix_cache_disk", "17179869184", "--prefix-cache-disk", "16GB"},
		{"prefix_cache_disk", "4 GB", "--prefix-cache-disk", "4GB"},
		{"prefix_cache_disk", "4GiB", "--prefix-cache-disk", "4GB"},
		{"prefix_cache_disk", "4096", "--prefix-cache-disk", "4KB"},
		{"prefix_cache_disk", "garbage", "--prefix-cache-disk", "garbage"},
		{"max_resident_mem", "24G", "--max-resident-mem", "24GB"},
		{"max_resident_mem", "24GB", "--max-resident-mem", "24GB"},
		{"max_resident_mem", "auto", "--max-resident-mem", "auto"},
		{"max_resident_mem", "0", "--max-resident-mem", "0"},
		{"prefix_cache_mem", "2G", "--prefix-cache-mem", "2GB"},
		{"prefix_cache_mem", "off", "--prefix-cache-mem", "off"},
	}
	for _, tc := range cases {
		plan := launchMLXServe(bin, "/models/x", "mlx", map[string]any{tc.key: tc.in}, nil, 8000)
		if got := flagValue(plan.Args, tc.flag); got != tc.want {
			t.Errorf("%s=%q: %s = %q, want %q (args %v)", tc.key, tc.in, tc.flag, got, tc.want, plan.Args)
		}
	}
	// sentinels drop the SSD tier flag entirely, any case
	for _, in := range []string{"off", "OFF", " Off ", "0"} {
		plan := launchMLXServe(bin, "/models/x", "mlx", map[string]any{"prefix_cache_disk": in}, nil, 8000)
		if strings.Contains(strings.Join(plan.Args, " "), "--prefix-cache-disk") {
			t.Errorf("prefix_cache_disk=%q must omit the flag: %v", in, plan.Args)
		}
	}
	// unset prefix_cache_mem keeps the engine default (2GB)
	plan := launchMLXServe(bin, "/models/x", "mlx", nil, nil, 8000)
	if strings.Contains(strings.Join(plan.Args, " "), "--prefix-cache-mem") {
		t.Errorf("unset prefix_cache_mem must omit the flag: %v", plan.Args)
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
		`"hot_cache_bytes":0,"mlx_cache_bytes":0,"ane_int8_bytes":4194304,"ane_layers":12,` +
		`"requests_prefilling":0,"batched_group_size":0},` +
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
	if m.Gauges.AneInt8Bytes != 4194304 || m.Gauges.AneLayers != 12 {
		t.Fatalf("ANE gauges: %+v", m.Gauges)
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

func TestLaunchLlamaCppFlags(t *testing.T) {
	gguf := t.TempDir()
	if err := os.WriteFile(filepath.Join(gguf, "m.gguf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	draftDir := filepath.Join(t.TempDir(), "dg")
	if err := os.MkdirAll(draftDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mmproj := filepath.Join(t.TempDir(), "vision.mmproj")
	if err := os.WriteFile(mmproj, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(draftDir, "draft.gguf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fl := func(m map[string]any) string {
		t.Helper()
		plan, err := launchLlamaCpp("/bin/llama-server", "m", gguf, "gguf", m, nil, 8000)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(plan.Args, " ")
	}
	// every key lands on its exact arg (flag names verified against the
	// installed llama-b12902 --help)
	got := fl(map[string]any{
		"max_context":               "32768",
		"kv_quant":                  "8",
		"llama_parallel":            "2",
		"llama_flash_attn":          "on",
		"llama_swa_full":            "on",
		"llama_gpu_layers":          "all",
		"llama_cpu_moe":             "on",
		"llama_n_cpu_moe":           "4",
		"llama_batch_size":          "1024",
		"llama_ubatch_size":         "256",
		"llama_kv_unified":          "on",
		"llama_kv_unified_per_slot": "8192",
		"llama_cache_ram":           "4096",
		"llama_load_mode":           "mlock",
		"llama_threads":             "8",
		"llama_keep":                "16",
		"draft_path":                draftDir,
		"llama_spec_n_max":          "4",
		"llama_spec_type":           "mtp-ngram",
		"llama_split_mode":          "tensor",
		"llama_reasoning_budget":    "32768",
		"llama_ple":                 "/models/engram/Qwen4-engram-Q8_0.gguf",
		"llama_mmproj":              mmproj,
		"llama_kv_offload":          "off",
		"llama_threads_batch":       "8",
		"llama_swa_checkpoints":     "16",
		"llama_defrag_thold":        "0.3",
		"llama_cache_reuse":         "128",
		"llama_ctx_checkpoints":     "8",
		"llama_lora":                "/loras/writer.gguf=0.8, /loras/coder.gguf",
		"llama_control_vector":      "/vec/ctrl.gguf",
		"llama_override_tensor":     "exps=CPU, attn_v=CPU",
	})
	for _, want := range []string{
		"--host 127.0.0.1 --port 8000 --metrics --no-webui --model " + filepath.Join(gguf, "m.gguf") + " --alias m",
		"-c 32768",
		"--cache-type-k q8_0 --cache-type-v q8_0",
		"-np 2",
		"-fa on",
		"--swa-full",
		"-ngl all",
		"--cpu-moe",
		"--n-cpu-moe 4",
		"-b 1024",
		"-ub 256",
		"-kvu",
		"--kv-unified-per-slot 8192",
		"--cache-ram 4096",
		"-lm mlock",
		"-t 8",
		"--keep 16",
		"--model-draft " + filepath.Join(draftDir, "draft.gguf"),
		"--spec-draft-n-max 4",
		"--spec-type draft-mtp,ngram-mod",
		"--split-mode tensor",
		"--reasoning-budget 32768",
		"--ple /models/engram/Qwen4-engram-Q8_0.gguf",
		"--mmproj " + mmproj,
		"-nkvo",
		"-tb 8",
		"--swa-checkpoints 16",
		"--defrag-thold 0.3",
		"--cache-reuse 128",
		"--ctx-checkpoints 8",
		"--lora-scaled /loras/writer.gguf 0.8",
		"--lora /loras/coder.gguf",
		"--control-vector /vec/ctrl.gguf",
		"--override-tensor exps=CPU",
		"--override-tensor attn_v=CPU",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	// kv_quant 4 → q4_0, kv_unified off → --no-kvu
	got = fl(map[string]any{"kv_quant": "4", "llama_kv_unified": "off"})
	if !strings.Contains(got, "--cache-type-k q4_0 --cache-type-v q4_0") || !strings.Contains(got, "--no-kvu") {
		t.Errorf("off/4 mappings wrong: %q", got)
	}
	// an empty set omits every optional arg (llama.cpp defaults apply)
	got = fl(nil)
	for _, gone := range []string{"-fa", "--swa-full", "-ngl", "--cpu-moe", "-b ", "-ub ", "-kvu", "--cache-ram", "-lm", "-t ", "--keep"} {
		if strings.Contains(got, gone) {
			t.Errorf("empty set must omit %q: %q", gone, got)
		}
	}
}

func TestLaunchLlamaCppQwen4Defaults(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Qwen4-35B-A3B-UD-IQ4_XS.gguf"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mmproj-F16.gguf"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	launch := func(overrides map[string]any) string {
		t.Helper()
		plan, err := launchLlamaCpp("/bin/llama-server", "unsloth/Qwen4-35B-A3B-GGUF", dir, "gguf", overrides, nil, 8000)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(plan.Args, " ")
	}

	got := launch(nil)
	for _, want := range []string{
		"-c 8192", "-np 4", "-kvu", "--cache-type-k q8_0", "--cache-type-v q8_0",
		"-fa on", "--no-context-shift", "--spec-type draft-mtp,ngram-mod",
		"--spec-draft-n-max 2", "--spec-ngram-mod-n-match 24",
		"--spec-ngram-mod-n-min 48", "--spec-ngram-mod-n-max 64",
		"--reasoning on", "--reasoning-preserve", "--ctx-checkpoints 6",
		"-lm mmap+mlock", "--fit on", "--fit-target 2005",
		"--mmproj " + filepath.Join(dir, "mmproj-F16.gguf"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Qwen4 default missing %q: %q", want, got)
		}
	}

	got = launch(map[string]any{
		"max_context":      "32768",
		"llama_parallel":   "2",
		"llama_spec_type":  "mtp",
		"llama_spec_n_max": "1",
		"llama_fit":        "off",
		"llama_fit_target": "4096",
	})
	for _, want := range []string{"-c 32768", "-np 2", "--spec-type draft-mtp", "--spec-draft-n-max 1", "--fit off", "--fit-target 4096"} {
		if !strings.Contains(got, want) {
			t.Errorf("Qwen4 override missing %q: %q", want, got)
		}
	}
	for _, gone := range []string{"-np 4", "--spec-type draft-mtp,ngram-mod", "--spec-draft-n-max 2", "--fit on", "--fit-target 2005"} {
		if strings.Contains(got, gone) {
			t.Errorf("Qwen4 override did not replace %q: %q", gone, got)
		}
	}

	dflashDir := t.TempDir()
	dflash := filepath.Join(dflashDir, "dflash2-Qwen4-35B-A3B-BF16.gguf")
	if err := os.WriteFile(dflash, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = launch(map[string]any{"draft_path": dflashDir})
	if strings.Count(got, "--spec-type") != 1 ||
		!strings.Contains(got, "--spec-type draft-dflash2") ||
		!strings.Contains(got, "--model-draft "+dflash) ||
		!strings.Contains(got, "--spec-draft-n-max 7") {
		t.Fatalf("DFlash2 launch: %q", got)
	}
	for _, gone := range []string{"draft-simple", "draft-mtp", "ngram-mod", "--spec-ngram-mod-"} {
		if strings.Contains(got, gone) {
			t.Errorf("DFlash2 leaked %q: %q", gone, got)
		}
	}

	mlxDraft := t.TempDir()
	plan, err := launchLlamaCpp("/bin/llama-server", "unsloth/Qwen4-35B-A3B-GGUF", dir, "gguf",
		map[string]any{"draft_path": mlxDraft}, nil, 8000)
	if err == nil || plan.Bin != "" {
		t.Fatalf("non-GGUF draft accepted: plan=%+v err=%v", plan, err)
	}
}

// TestLaunchLlamaCppEngineOptions: the Settings → Engine → llama.cpp map
// rides the launch options into the argv (per-model flags still win).
func TestLaunchLlamaCppEngineOptions(t *testing.T) {
	gguf := t.TempDir()
	if err := os.WriteFile(filepath.Join(gguf, "m.gguf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := launchLlamaCpp("/bin/llama-server", "m", gguf, "gguf", nil, map[string]string{
		"llama_slots_save":          "on",
		"llama_no_cont_batching":    "on",
		"llama_context_shift":       "on",
		"llama_no_warmup":           "on",
		"llama_jinja":               "on",
		"llama_chat_template":       "custom.jinja",
		"llama_threads_http":        "4",
		"llama_log_verbosity":       "2",
		"llama_api_key":             "sk-test",
		"llama_no_cache_idle_slots": "on",
	}, 8000)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(plan.Args, " ")
	for _, want := range []string{
		"--no-cont-batching",
		"--context-shift",
		"--no-warmup",
		"--jinja",
		"--chat-template custom.jinja",
		"--threads-http 4",
		"--log-verbosity 2",
		"--slots --slot-save-path " + filepath.Join(store.DataDir(), "slots", modelCacheDirName("m")),
		"--api-key sk-test",
		"--no-cache-idle-slots",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	// slot persistence is default-on: an unset llama_slots_save still
	// snapshots slot state; only an explicit "off" drops it
	plan, err = launchLlamaCpp("/bin/llama-server", "m", gguf, "gguf", nil, map[string]string{}, 8000)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(plan.Args, " "); !strings.Contains(got, "--slots --slot-save-path "+filepath.Join(store.DataDir(), "slots", modelCacheDirName("m"))) {
		t.Errorf("default must persist slot state: %q", got)
	}
	plan, err = launchLlamaCpp("/bin/llama-server", "m", gguf, "gguf", nil, map[string]string{"llama_slots_save": "off"}, 8000)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(plan.Args, " "); strings.Contains(got, "--slots") {
		t.Errorf("llama_slots_save=off must drop slot persistence: %q", got)
	}
}

func TestMLXServeSkipsMissingDraft(t *testing.T) {
	plan := launchMLXServe("/bin/mlx-serve", "/models/m", "safetensors",
		map[string]any{"draft_path": filepath.Join(t.TempDir(), "gone")}, nil, 8000)
	for _, a := range plan.Args {
		if a == "--drafter" {
			t.Fatalf("a missing draft must not be passed to mlx-serve: %v", plan.Args)
		}
	}
}

func TestDraftKindFromName(t *testing.T) {
	for path, want := range map[string]string{
		"/d/Qwen3.6-DFlash2":                "dflash2",
		"/d/Flint-DFlash":                   "dflash",
		"/d/MiniCPM5-15B-A2.5B-DSpark.gguf": "dspark",
		"/d/plain-draft":                    "draft",
		"":                                  "",
	} {
		if got := draftKind(path); got != want {
			t.Fatalf("draftKind(%q) = %q, want %q", path, got, want)
		}
	}
}

// A DSpark draft must reach llama.cpp as draft-dspark, not the plain draft
// method; an explicit spec type set on the model wins over the name.
func TestLaunchLlamaCppDSparkDraft(t *testing.T) {
	gguf := t.TempDir()
	if err := os.WriteFile(filepath.Join(gguf, "m.gguf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	draft := filepath.Join(t.TempDir(), "MiniCPM5-DSpark.gguf")
	if err := os.WriteFile(draft, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	joined := func(ovr map[string]any) string {
		plan, err := launchLlamaCpp("/bin/llama-server", "m", gguf, "gguf", ovr, nil, 8000)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(plan.Args, " ")
	}
	if got := joined(map[string]any{"draft_path": draft}); !strings.Contains(got, "--spec-type draft-dspark") {
		t.Fatalf("DSpark draft must use draft-dspark: %s", got)
	}
	if got := joined(map[string]any{"draft_path": draft, "llama_spec_type": "dflash"}); !strings.Contains(got, "--spec-type draft-dflash") || strings.Contains(got, "draft-dspark") {
		t.Fatalf("explicit spec type must win over the draft name: %s", got)
	}
}

// DSpark drafts are llama.cpp only: mlx-serve must not receive one.
func TestMLXServeSkipsDSparkDraft(t *testing.T) {
	draft := filepath.Join(t.TempDir(), "MiniCPM5-DSpark.gguf")
	if err := os.WriteFile(draft, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := launchMLXServe("/bin/mlx-serve", "/models/m", "safetensors",
		map[string]any{"draft_path": draft}, nil, 8000)
	for _, a := range plan.Args {
		if a == "--drafter" {
			t.Fatalf("a DSpark draft must not reach mlx-serve: %v", plan.Args)
		}
	}
}
