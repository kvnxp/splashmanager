package splash

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"splashmanager/store"
)

// EngineLaunch is the resolved command for serving one model with one
// engine: the executable to run, its argv (the engine's own subcommand and
// serve flags first) and any extra env entries the engine needs (the native
// mlx-serve binary loads its dylibs from <dir>/lib).
type EngineLaunch struct {
	Kind EngineKind
	Bin  string
	Args []string
	Env  []string
}

// launchEngine resolves the command that serves one model with one engine.
// EngineSplash keeps the historical path (the runtime launcher prepares the
// model and spawns the native engine, which speaks the SPLH pipe); EngineMLXServe
// runs the native mlx-serve binary directly, which serves the HTTP surface
// itself. persistentTakesValue asks the launcher whether --persistent-cache
// takes a spelled value (older engines) or is a bare flag.
func launchEngine(kind EngineKind, binPath, modelID, modelPath, format string, overrideFlags map[string]any, launchOpts map[string]string, port int, persistentTakesValue bool) (EngineLaunch, error) {
	switch kind {
	case EngineMLXServe:
		if binPath == "" {
			return EngineLaunch{}, fmt.Errorf("mlx-serve not installed — install it in Settings → Engine")
		}
		return launchMLXServe(binPath, modelPath, format, overrideFlags, launchOpts, port), nil
	case EngineLlamaCpp:
		if binPath == "" {
			return EngineLaunch{}, fmt.Errorf("llama.cpp not installed — install it in Settings → Engine")
		}
		return launchLlamaCpp(binPath, modelID, modelPath, format, overrideFlags, launchOpts, port)
	default:
		bin, launchArgs, err := launchCmd(binPath)
		if err != nil {
			return EngineLaunch{}, err
		}
		args := buildServeArgs(modelID, modelPath, overrideFlags, launchOpts, port, persistentCacheTakesValue(bin, launchArgs))
		args = append(launchArgs, args...)
		return EngineLaunch{Kind: kind, Bin: bin, Args: args}, nil
	}
}

// launchMLXServe builds the mlx-serve serve argv. The server starts
// headless — `--model-dir <model>` is the wrong shape (mlx-serve discovers
// model dirs as siblings of a --model-dir parent, so a model dir discovers
// 0); the model loads by path via /v1/load-model after the server listens.
// It binds loopback (the engine defaults to 0.0.0.0 — LAN-wide); its dylibs
// live in <dir>/lib.
func launchMLXServe(binPath, modelPath, format string, overrideFlags map[string]any, launchOpts map[string]string, port int) EngineLaunch {
	gguf := strings.EqualFold(format, "gguf")
	env := []string{}
	if binPath != "" {
		env = append(env, "DYLD_LIBRARY_PATH="+filepath.Join(filepath.Dir(binPath), "lib"))
	}
	// --metrics always: the engine exposes Prometheus metrics at
	// /metrics (+/metrics.json and a panel on the index page)
	args := []string{"serve", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--metrics"}
	// mlx-serve flags the app maps (docs/mlx-serve.md): unknown keys are
	// never passed — the engine fails hard on an unrecognized flag.
	if v := stringDefault(overrideFlags["max_tokens"], launchOpts["max_tokens"]); v != "" {
		args = append(args, "--max-tokens", v)
	}
	if v := stringDefault(overrideFlags["max_context"], launchOpts["max_context"]); v != "" && v != "auto" {
		args = append(args, "--ctx-size", v)
	}
	// idle weights eviction — the mlx-serve analog of splash's --idle-release
	if v := stringDefault(overrideFlags["idle_release"], launchOpts["idle_release"]); v != "" && v != "off" {
		args = append(args, "--idle-evict-secs", v)
	}
	// the draft checkpoint: splash's --draft-model analog
	if v := stringDefault(overrideFlags["draft_path"], launchOpts["draft_path"]); v != "" {
		args = append(args, "--drafter", v)
	}
	// KV quantization speaks {off, 4, 8} (splash speaks {int8, bf16}). For
	// GGUF the quant rides on the embedded llama.cpp (its own flag — the
	// MLX --kv-quant does not reach it, the context line kept reporting
	// "KV F16"); safetensors take --kv-quant plus the attention path (docs:
	// kv-attn-mode is the read path for quantized KV)
	if v := stringDefault(overrideFlags["kv_quant"], launchOpts["kv_quant"]); v == "4" || v == "8" {
		if gguf {
			args = append(args, "--llama-kv-quant", "q"+v)
		} else {
			args = append(args, "--kv-quant", v)
			if a := stringDefault(overrideFlags["kv_attn_mode"], launchOpts["kv_attn_mode"]); a != "" && a != "auto" {
				args = append(args, "--kv-attn-mode", a)
			}
		}
	}
	// the .gguf engine selector: auto (the default) omits — and it only
	// maps for gguf models (safetensors ignore the selector)
	if v := stringDefault(overrideFlags["gguf_engine"], launchOpts["gguf_engine"]); (v == "ds4" || v == "llama") && gguf {
		args = append(args, "--engine", v)
	}
	// embeddings: cap the per-input token ceiling for /v1/embeddings
	if v := stringDefault(overrideFlags["embedding_max_length"], launchOpts["embedding_max_length"]); v != "" {
		args = append(args, "--embedding-max-length", v)
	}
	// the model's type tag steers how it is served: a pure-text LLM runs
	// without the vision encoder (docs/mlx-serve.md --no-vision), a VLM keeps
	// vision enabled (the default), embeddings need no extra flag.
	switch stringDefault(overrideFlags[store.OverrideModelType], launchOpts[store.OverrideModelType]) {
	case store.ModelTypeLLM:
		args = append(args, "--no-vision")
	}
	// engine-level options (Settings → Engine → MLX-serve, merged into the
	// launch options at LoadModel — unset values omit the engine default)
	if v := stringDefault(overrideFlags["os_reserve_gib"], launchOpts["os_reserve_gib"]); v != "" {
		args = append(args, "--os-reserve-gib", v)
	}
	if stringDefault(overrideFlags["skip_mem_preflight"], launchOpts["skip_mem_preflight"]) == "on" {
		args = append(args, "--skip-mem-preflight")
	}
	if v := stringDefault(overrideFlags["max_resident_mem"], launchOpts["max_resident_mem"]); v != "" {
		args = append(args, "--max-resident-mem", v)
	}
	if v := stringDefault(overrideFlags["wired_margin_gib"], launchOpts["wired_margin_gib"]); v != "" {
		args = append(args, "--wired-margin-gib", v)
	}
	// warmup strategy: eager (the default) omits
	switch stringDefault(overrideFlags["warmup"], launchOpts["warmup"]) {
	case "full":
		args = append(args, "--warmup-full")
	case "skip":
		args = append(args, "--no-warmup-eager")
	}
	// prefill and PLE placement are model-specific. Their values do not
	// inherit engine-level MLX settings, so one model cannot change another.
	if v := stringDefault(overrideFlags["prefill_chunk"], ""); v != "" {
		args = append(args, "--prefill-chunk", v)
	}
	if stringDefault(overrideFlags["ple_gpu"], "") == "on" {
		args = append(args, "--ple-gpu")
	}
	if v := stringDefault(overrideFlags["timeout"], launchOpts["timeout"]); v != "" {
		args = append(args, "--timeout", v)
	}
	if v := stringDefault(overrideFlags["log_level"], launchOpts["log_level"]); v != "" {
		args = append(args, "--log-level", v)
	}
	if v := stringDefault(overrideFlags["max_resident_models"], launchOpts["max_resident_models"]); v != "" {
		args = append(args, "--max-resident-models", v)
	}
	if v := stringDefault(overrideFlags["prefix_cache_entries"], launchOpts["prefix_cache_entries"]); v != "" {
		args = append(args, "--prefix-cache-entries", v)
	}
	return EngineLaunch{Kind: EngineMLXServe, Bin: binPath, Args: args, Env: env}
}

// launchLlamaCpp builds the llama-server argv for a GGUF model: the model
// loads AT STARTUP from the gguf file (llama.cpp has no load-model API), the
// alias names it after the app's registry id so /v1/models reports it and
// the poll loop reaches ready.
func launchLlamaCpp(binPath, modelID, modelPath, format string, overrideFlags map[string]any, launchOpts map[string]string, port int) (EngineLaunch, error) {
	gguf := store.GgufFileIn(modelPath)
	if gguf == "" {
		return EngineLaunch{}, fmt.Errorf("no .gguf file in %s", modelPath)
	}
	if !strings.EqualFold(format, "gguf") {
		return EngineLaunch{}, fmt.Errorf("llama.cpp serves .gguf models only")
	}
	args := []string{"--host", "127.0.0.1", "--port", strconv.Itoa(port), "--metrics", "--no-webui",
		"--model", gguf, "--alias", modelID}
	// context: empty/auto omits — llama.cpp derives it from the gguf
	// (gpt-oss declares its native 131072, unlike mlx-serve's clamp)
	if v := stringDefault(overrideFlags["max_context"], launchOpts["max_context"]); v != "" && v != "auto" {
		args = append(args, "-c", v)
	}
	// KV quantization: {off,4,8} → --cache-type-k/v q8_0/q4_0
	if v := stringDefault(overrideFlags["kv_quant"], launchOpts["kv_quant"]); v == "8" || v == "4" {
		q := "q8_0"
		if v == "4" {
			q = "q4_0"
		}
		args = append(args, "--cache-type-k", q, "--cache-type-v", q)
	}
	// parallel sequences: llama.cpp defaults to 1 (unlike mlx-serve's 4) —
	// the KV is allocated per sequence, so this is the big memory lever
	if v := stringDefault(overrideFlags["llama_parallel"], launchOpts["llama_parallel"]); v != "" {
		args = append(args, "-np", v)
	}
	// llama.cpp launch levers (flag names verified against llama-b12902).
	// Every key is per-model flag or general launch option with the same
	// precedence; empty = omit → llama.cpp's own default applies.
	ovr := func(k string) string { return stringDefault(overrideFlags[k], launchOpts[k]) }
	if v := ovr("llama_flash_attn"); v == "on" || v == "off" {
		args = append(args, "-fa", v)
	}
	if v := ovr("llama_swa_full"); v == "on" {
		args = append(args, "--swa-full")
	}
	if v := ovr("llama_gpu_layers"); v != "" {
		args = append(args, "-ngl", v)
	}
	if v := ovr("llama_cpu_moe"); v == "on" {
		args = append(args, "--cpu-moe")
	}
	if v := ovr("llama_n_cpu_moe"); v != "" {
		args = append(args, "--n-cpu-moe", v)
	}
	if v := ovr("llama_batch_size"); v != "" {
		args = append(args, "-b", v)
	}
	if v := ovr("llama_ubatch_size"); v != "" {
		args = append(args, "-ub", v)
	}
	if v := ovr("llama_kv_unified"); v == "on" {
		args = append(args, "-kvu")
	} else if v == "off" {
		args = append(args, "--no-kvu")
	}
	if v := ovr("llama_kv_unified_per_slot"); v != "" {
		args = append(args, "--kv-unified-per-slot", v)
	}
	if v := ovr("llama_cache_ram"); v != "" {
		args = append(args, "--cache-ram", v)
	}
	if v := ovr("llama_load_mode"); v != "" && strings.Contains(v, "mmap") || strings.Contains(v, "mlock") || v == "none" || v == "dio" {
		args = append(args, "-lm", v)
	}
	if v := ovr("llama_threads"); v != "" {
		args = append(args, "-t", v)
	}
	if v := ovr("llama_keep"); v != "" {
		args = append(args, "--keep", v)
	}
	// engine-level options (Settings → Engine → llama.cpp) ride the same
	// precedence chain: per-model flag > engine option > llama.cpp default
	if ovr("llama_no_cont_batching") == "on" {
		args = append(args, "--no-cont-batching")
	}
	if ovr("llama_context_shift") == "on" {
		args = append(args, "--context-shift")
	}
	if ovr("llama_no_warmup") == "on" {
		args = append(args, "--no-warmup")
	}
	if ovr("llama_jinja") == "on" {
		args = append(args, "--jinja")
	}
	if v := ovr("llama_chat_template"); v != "" {
		args = append(args, "--chat-template", v)
	}
	if v := ovr("llama_threads_http"); v != "" {
		args = append(args, "--threads-http", v)
	}
	if v := ovr("llama_log_verbosity"); v != "" {
		args = append(args, "--log-verbosity", v)
	}
	// speculative decoding: draft_path (shared with the other engines) is
	// a draft GGUF or a directory containing one
	if v := ovr("draft_path"); v != "" {
		draft := store.GgufFileIn(v)
		if draft == "" {
			draft = v // already a .gguf path
		}
		args = append(args, "--spec-type", "draft-simple", "--model-draft", draft)
	}
	if v := ovr("llama_spec_n_max"); v != "" {
		args = append(args, "--spec-draft-n-max", v)
	}
	if v := ovr("llama_mmproj"); v != "" {
		args = append(args, "--mmproj", v)
	}
	if ovr("llama_no_mmproj") == "on" {
		args = append(args, "--no-mmproj")
	}
	if ovr("llama_kv_offload") == "off" {
		args = append(args, "-nkvo")
	}
	if v := ovr("llama_threads_batch"); v != "" {
		args = append(args, "-tb", v)
	}
	if v := ovr("llama_swa_checkpoints"); v != "" {
		args = append(args, "--swa-checkpoints", v)
	}
	if v := ovr("llama_defrag_thold"); v != "" {
		args = append(args, "--defrag-thold", v)
	}
	if v := ovr("llama_cache_reuse"); v != "" {
		args = append(args, "--cache-reuse", v)
	}
	if v := ovr("llama_ctx_checkpoints"); v != "" {
		args = append(args, "--ctx-checkpoints", v)
	}
	if v := ovr("llama_api_key"); v != "" {
		args = append(args, "--api-key", v)
	}
	if ovr("llama_no_cache_idle_slots") == "on" {
		args = append(args, "--no-cache-idle-slots")
	}
	// LoRA adapters / control vectors / tensor placement overrides: text
	// lists in the modal — comma-separated. "path=scale" entries scale the
	// adapter (--lora-scaled); a bare path uses --lora (scale 1).
	if v := ovr("llama_lora"); v != "" {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if path, scale, ok := strings.Cut(part, "="); ok {
				args = append(args, "--lora-scaled", path, scale)
			} else {
				args = append(args, "--lora", part)
			}
		}
	}
	if v := ovr("llama_control_vector"); v != "" {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				args = append(args, "--control-vector", part)
			}
		}
	}
	if v := ovr("llama_override_tensor"); v != "" {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				args = append(args, "--override-tensor", part)
			}
		}
	}
	if ovr("llama_slots_save") == "on" {
		// --slots enables the /slots endpoint; --slot-save-path enables the
		// save/restore slot actions (state files land in the data dir)
		dir := filepath.Join(store.DataDir(), "slots")
		_ = os.MkdirAll(dir, 0o755)
		args = append(args, "--slots", "--slot-save-path", dir)
	}
	return EngineLaunch{Kind: EngineLlamaCpp, Bin: binPath, Args: args}, nil
}
