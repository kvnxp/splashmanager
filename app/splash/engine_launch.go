package splash

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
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
	// Warnings ride along to be logged before launch (launchEngine is a
	// pure resolver with no logger); the load proceeds despite them.
	Warnings []string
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
		// Glimmer fractional_q4 preflight (glimmer_preflight.go): the
		// draft resolved exactly like buildServeArgs (per-model override
		// over the launch option, existing dir, non-DSpark)
		draft := ""
		if d := stringDefault(overrideFlags[store.OverrideDraftPath], launchOpts[store.OverrideDraftPath]); d != "" && pathExists(d) && draftKind(d) != "dspark" {
			draft = d
		}
		fatal, warn := glimmerPreflight(modelPath, draft)
		if fatal != "" {
			return EngineLaunch{}, fmt.Errorf("%s", fatal)
		}
		args := buildServeArgs(modelID, modelPath, overrideFlags, launchOpts, port, persistentCacheTakesValue(bin, launchArgs))
		args = append(launchArgs, args...)
		launch := EngineLaunch{Kind: kind, Bin: bin, Args: args}
		if warn != "" {
			launch.Warnings = []string{warn}
		}
		return launch, nil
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
	// DSpark drafts are llama.cpp only: mlx-serve is not verified with them
	if v := stringDefault(overrideFlags["draft_path"], launchOpts["draft_path"]); v != "" && pathExists(v) && draftKind(v) != "dspark" {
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
	v := stringDefault(overrideFlags["gguf_engine"], launchOpts["gguf_engine"])
	if gguf && stringDefault(overrideFlags["mlx_gguf"], launchOpts["mlx_gguf"]) == "on" {
		args = append(args, "--mlx-gguf")
	} else if gguf && (v == "ds4" || v == "llama") {
		args = append(args, "--engine", v)
	} else if gguf && v == "" {
		// v26.12.2+ supports Qwen4 GGUF on the native MLX path.
		// This is deliberately opt-in by per-model override; without it,
		// keep the existing Auto/--engine behavior for compatibility.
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
	// ANE controls are per-model; safetensors/MLX and GGUF no-vision both
	// share these flags, while llama.cpp never enters this launch path.
	if stringDefault(overrideFlags["ane_mlx"], launchOpts["ane_mlx"]) == "on" {
		args = append(args, "--ane")
	}
	if stringDefault(overrideFlags["ane_prefill"], launchOpts["ane_prefill"]) == "on" {
		args = append(args, "--ane-prefill")
	}
	if v := stringDefault(overrideFlags["ane_slots"], launchOpts["ane_slots"]); v != "" {
		args = append(args, "--ane-slots", v)
	}
	if stringDefault(overrideFlags["ane_image"], launchOpts["ane_image"]) == "on" {
		args = append(args, "--ane-image")
	}
	if stringDefault(overrideFlags["ane_video"], launchOpts["ane_video"]) == "on" {
		args = append(args, "--ane-video")
	}
	if stringDefault(overrideFlags["ane_audio"], launchOpts["ane_audio"]) == "on" {
		args = append(args, "--ane-audio")
	}
	if v := stringDefault(overrideFlags["ane_split"], launchOpts["ane_split"]); v != "" {
		args = append(args, "--ane-split", v)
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
		if n, ok := normalizeMLXSize(v); ok {
			v = n
		}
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
	if v := stringDefault(overrideFlags["prefix_cache_mem"], launchOpts["prefix_cache_mem"]); v != "" {
		if n, ok := normalizeMLXSize(v); ok {
			v = n
		}
		args = append(args, "--prefix-cache-mem", v)
	}
	// prefix cache SSD tier: the hot prefix cache is RAM-only by default, so
	// a restart loses every cached prompt prefix. The app defaults the SSD
	// tier on (4GB) — the engine persists it under ~/.mlx-serve/kv-cache and
	// restores prefixes across restarts. "0"/"off" (or an explicit empty
	// opt-out) turns it off; a size like 8G sets the budget (stored sizes
	// are normalized to the engine's <n>{KB,MB,GB} grammar at launch).
	prefixDisk := stringDefault(overrideFlags["prefix_cache_disk"], launchOpts["prefix_cache_disk"])
	if prefixDisk == "" {
		prefixDisk = "4GB"
	}
	switch strings.ToLower(strings.TrimSpace(prefixDisk)) {
	case "0", "off":
	default:
		if n, ok := normalizeMLXSize(prefixDisk); ok {
			prefixDisk = n
		}
		args = append(args, "--prefix-cache-disk", prefixDisk)
	}
	if v := stringDefault(overrideFlags["shutdown_persist_secs"], launchOpts["shutdown_persist_secs"]); v != "" {
		args = append(args, "--shutdown-persist-secs", v)
	}
	return EngineLaunch{Kind: EngineMLXServe, Bin: binPath, Args: args, Env: env}
}

// normalizeMLXSize rewrites a stored size into the grammar mlx-serve
// accepts for its <n>{KB,MB,GB} flags (max-resident-mem, prefix-cache-mem,
// prefix-cache-disk): an integer amount plus KB, MB or GB — single-letter
// units ("4G"), fractions ("1.5GB"), spaces ("4 GB"), "GiB" and "TB" are
// all rejected by the engine at parse time. Stored values come from the
// UI size inputs, which speak the Splash dialect ("24G", "4096M", bare
// byte counts), so translation happens here at launch. Units are binary
// (K=1024, M=1024², G=1024³, T=1024⁴); the result uses the largest unit
// that divides the byte count exactly, sub-KB remainders round up to KB.
// The sentinels "0"/"off"/"auto" pass through lowercase. ok=false means
// the value is not a size at all — callers pass it through unchanged so
// the engine's own error names the bad value.
func normalizeMLXSize(v string) (string, bool) {
	t := strings.TrimSpace(v)
	if t == "" {
		return "", false
	}
	switch lower := strings.ToLower(t); lower {
	case "0", "off", "auto":
		return lower, true
	}
	// split the numeric amount from the unit suffix
	i := 0
	for i < len(t) && (t[i] >= '0' && t[i] <= '9' || t[i] == '.') {
		i++
	}
	amount, err := strconv.ParseFloat(t[:i], 64)
	if err != nil || amount <= 0 || math.IsInf(amount, 0) {
		return "", false
	}
	var mult float64
	switch unit := strings.ToUpper(strings.TrimSpace(t[i:])); unit {
	case "", "B":
		mult = 1
	case "K", "KB", "KIB":
		mult = 1 << 10
	case "M", "MB", "MIB":
		mult = 1 << 20
	case "G", "GB", "GIB":
		mult = 1 << 30
	case "T", "TB", "TIB":
		mult = 1 << 40
	default:
		return "", false
	}
	bytes := amount * mult
	for _, u := range []struct {
		mult   float64
		suffix string
	}{{1 << 30, "GB"}, {1 << 20, "MB"}, {1 << 10, "KB"}} {
		if q := bytes / u.mult; q >= 1 && q == math.Trunc(q) {
			return fmt.Sprintf("%d%s", int64(q), u.suffix), true
		}
	}
	return fmt.Sprintf("%dKB", int64(math.Ceil(bytes/(1<<10)))), true
}

// pathExists reports whether a draft directory or file is on disk; a stale
// draft path is left out of the launch instead of failing the engine.
func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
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
	qwen4 := strings.Contains(strings.ToLower(modelID+" "+modelPath+" "+gguf), "qwen4")
	args := []string{"--host", "127.0.0.1", "--port", strconv.Itoa(port), "--metrics", "--no-webui",
		"--model", gguf, "--alias", modelID}
	// context: empty/auto omits — llama.cpp derives it from the gguf
	// (gpt-oss declares its native 131072, unlike mlx-serve's clamp)
	maxContext := stringDefault(overrideFlags["max_context"], launchOpts["max_context"])
	if qwen4 && maxContext == "" {
		maxContext = "8192"
	}
	if maxContext != "" && maxContext != "auto" {
		args = append(args, "-c", maxContext)
	}
	// KV quantization: {off,4,8} → --cache-type-k/v q8_0/q4_0
	kvQuant := stringDefault(overrideFlags["kv_quant"], launchOpts["kv_quant"])
	if qwen4 && kvQuant == "" {
		kvQuant = "8"
	}
	if kvQuant == "8" || kvQuant == "4" {
		q := "q8_0"
		if kvQuant == "4" {
			q = "q4_0"
		}
		args = append(args, "--cache-type-k", q, "--cache-type-v", q)
	}
	// parallel sequences: llama.cpp defaults to 1 (unlike mlx-serve's 4) —
	// the KV is allocated per sequence, so this is the big memory lever
	parallel := stringDefault(overrideFlags["llama_parallel"], launchOpts["llama_parallel"])
	if qwen4 && parallel == "" {
		parallel = "4"
	}
	if parallel != "" {
		args = append(args, "-np", parallel)
	}
	// llama.cpp launch levers (flag names verified against llama-b12902).
	// Every key is per-model flag or general launch option with the same
	// precedence; empty = omit → llama.cpp's own default applies.
	ovr := func(k string) string { return stringDefault(overrideFlags[k], launchOpts[k]) }
	flashAttn := ovr("llama_flash_attn")
	if qwen4 && flashAttn == "" {
		flashAttn = "on"
	}
	if flashAttn == "on" || flashAttn == "off" {
		args = append(args, "-fa", flashAttn)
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
	kvUnified := ovr("llama_kv_unified")
	if qwen4 && kvUnified == "" {
		kvUnified = "on"
	}
	if kvUnified == "on" {
		args = append(args, "-kvu")
	} else if kvUnified == "off" {
		args = append(args, "--no-kvu")
	}
	if v := ovr("llama_kv_unified_per_slot"); v != "" {
		args = append(args, "--kv-unified-per-slot", v)
	}
	if v := ovr("llama_cache_ram"); v != "" {
		args = append(args, "--cache-ram", v)
	}
	loadMode := ovr("llama_load_mode")
	if qwen4 && loadMode == "" {
		loadMode = "mmap+mlock"
	}
	if loadMode != "" && (strings.Contains(loadMode, "mmap") || strings.Contains(loadMode, "mlock") || loadMode == "none" || loadMode == "dio") {
		args = append(args, "-lm", loadMode)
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
	contextShift := ovr("llama_context_shift")
	if qwen4 && contextShift == "" {
		contextShift = "off"
	}
	if contextShift == "on" {
		args = append(args, "--context-shift")
	} else if qwen4 && contextShift == "off" {
		args = append(args, "--no-context-shift")
	}
	if ovr("llama_no_warmup") == "on" {
		args = append(args, "--no-warmup")
	}
	jinja := ovr("llama_jinja")
	if qwen4 && jinja == "" {
		jinja = "on"
	}
	if jinja == "on" {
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
	// Speculative decoding: llama.cpp accepts GGUF only. Resolve directories
	// before building argv so an MLX/safetensors draft cannot reach the engine
	// as a directory and fail later with "failed to read magic".
	draftPath := ""
	if v := ovr("draft_path"); v != "" {
		draft, err := resolveLlamaDraft(v)
		if err != nil {
			return EngineLaunch{}, err
		}
		draftPath = draft
		args = append(args, "--model-draft", draft)
	}
	specNMax := ovr("llama_spec_n_max")
	draftType := draftKind(draftPath)
	if draftType == "dflash2" && specNMax == "" {
		specNMax = "7"
	} else if qwen4 && draftPath == "" && specNMax == "" {
		specNMax = "2"
	}
	if specNMax != "" {
		args = append(args, "--spec-draft-n-max", specNMax)
	}
	// an explicit spec type wins; otherwise the draft's name says which
	// speculative method it is (DFlash2, DFlash, DSpark, or a plain draft)
	specType := ovr("llama_spec_type")
	if specType == "" && draftPath != "" {
		specType = draftType
	} else if qwen4 && draftPath == "" && specType == "" {
		specType = "mtp-ngram"
	}
	if specType != "" {
		switch specType {
		case "draft":
			args = append(args, "--spec-type", "draft-simple")
		case "mtp":
			args = append(args, "--spec-type", "draft-mtp")
		case "dspark":
			args = append(args, "--spec-type", "draft-dspark")
		case "dflash":
			args = append(args, "--spec-type", "draft-dflash")
		case "dflash2":
			args = append(args, "--spec-type", "draft-dflash2")
		case "ngram":
			args = append(args, "--spec-type", "ngram-mod")
		case "mtp-ngram":
			args = append(args, "--spec-type", "draft-mtp,ngram-mod")
		}
	}
	if v := ovr("llama_split_mode"); v != "" {
		if v == "row" || v == "tensor" {
			args = append(args, "--split-mode", v)
		}
	}
	if v := ovr("llama_reasoning_budget"); v != "" {
		args = append(args, "--reasoning-budget", v)
	}
	usesNgram := specType == "ngram" || specType == "mtp-ngram"
	ngramMatch := ovr("llama_spec_ngram_match")
	if qwen4 && usesNgram && ngramMatch == "" {
		ngramMatch = "24"
	}
	if ngramMatch != "" {
		args = append(args, "--spec-ngram-mod-n-match", ngramMatch)
	}
	ngramMin := ovr("llama_spec_ngram_min")
	if qwen4 && usesNgram && ngramMin == "" {
		ngramMin = "48"
	}
	if ngramMin != "" {
		args = append(args, "--spec-ngram-mod-n-min", ngramMin)
	}
	ngramMax := ovr("llama_spec_ngram_max")
	if qwen4 && usesNgram && ngramMax == "" {
		ngramMax = "64"
	}
	if ngramMax != "" {
		args = append(args, "--spec-ngram-mod-n-max", ngramMax)
	}
	fit := ovr("llama_fit")
	if qwen4 && fit == "" {
		fit = "on"
	}
	if fit == "on" || fit == "off" {
		args = append(args, "--fit", fit)
	}
	fitTarget := ovr("llama_fit_target")
	if qwen4 && fitTarget == "" {
		fitTarget = "2005"
	}
	if fitTarget != "" {
		args = append(args, "--fit-target", fitTarget)
	}
	reasoning := ovr("llama_reasoning")
	if qwen4 && reasoning == "" {
		reasoning = "on"
	}
	if reasoning == "on" || reasoning == "off" {
		args = append(args, "--reasoning", reasoning)
	}
	reasoningPreserve := ovr("llama_reasoning_preserve")
	if qwen4 && reasoningPreserve == "" {
		reasoningPreserve = "on"
	}
	if reasoningPreserve == "on" {
		args = append(args, "--reasoning-preserve")
	} else if reasoningPreserve == "off" {
		args = append(args, "--no-reasoning-preserve")
	}
	if v := ovr("llama_ple"); v != "" {
		args = append(args, "--ple", v)
	}
	mmproj := ovr("llama_mmproj")
	if mmproj == "" && ovr("llama_no_mmproj") != "on" && qwen4 {
		for dir := modelPath; dir != ""; dir = filepath.Dir(dir) {
			entries, err := os.ReadDir(dir)
			if err == nil {
				for _, entry := range entries {
					name := strings.ToLower(entry.Name())
					if strings.Contains(name, "mmproj") && strings.HasSuffix(name, ".gguf") {
						mmproj = filepath.Join(dir, entry.Name())
						break
					}
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			if dir != modelPath && !strings.Contains(strings.ToLower(filepath.Base(dir)), "snapshot") {
				break
			}
		}
	}
	if mmproj != "" && pathExists(mmproj) {
		args = append(args, "--mmproj", mmproj)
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
	ctxCheckpoints := ovr("llama_ctx_checkpoints")
	if qwen4 && ctxCheckpoints == "" {
		ctxCheckpoints = "6"
	}
	if ctxCheckpoints != "" {
		args = append(args, "--ctx-checkpoints", ctxCheckpoints)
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
	// --slots enables the /slots endpoint and lets idle slots snapshot into
	// the prompt cache; --slot-save-path persists slot state under the app
	// data dir (per-model subfolder) so the session library and KV state
	// survive engine restarts. Default on; an explicit "off" drops both.
	if ovr("llama_slots_save") != "off" {
		dir := filepath.Join(store.DataDir(), "slots", modelCacheDirName(modelID))
		_ = os.MkdirAll(dir, 0o755)
		args = append(args, "--slots", "--slot-save-path", dir)
	}
	return EngineLaunch{Kind: EngineLlamaCpp, Bin: binPath, Args: args}, nil
}

// draftKind names the speculative method a draft file is for, from its
// name: dflash2, dflash, dspark, or "draft" for any other draft model.
// "" when there is no draft.
func draftKind(path string) string {
	lower := strings.ToLower(path)
	switch {
	case path == "":
		return ""
	case strings.Contains(lower, "dflash2"):
		return "dflash2"
	case strings.Contains(lower, "dspark"):
		return "dspark"
	case strings.Contains(lower, "dflash"):
		return "dflash"
	default:
		return "draft"
	}
}

func resolveLlamaDraft(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("llama.cpp draft not found: %s: %w", path, err)
	}
	if !fi.IsDir() {
		if strings.EqualFold(filepath.Ext(path), ".gguf") {
			return path, nil
		}
		return "", fmt.Errorf("llama.cpp draft must be a GGUF file: %s", path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return "", fmt.Errorf("read llama.cpp draft directory %s: %w", path, err)
	}
	var candidates []string
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".gguf") ||
			strings.Contains(name, "mmproj") || strings.Contains(name, "imatrix") {
			continue
		}
		candidates = append(candidates, filepath.Join(path, entry.Name()))
	}
	sort.Slice(candidates, func(i, j int) bool {
		rank := func(path string) int {
			lower := strings.ToLower(filepath.Base(path))
			switch {
			case strings.Contains(lower, "dflash2"):
				return 0
			case strings.Contains(lower, "dspark"):
				return 1
			case strings.Contains(lower, "dflash"):
				return 1
			case strings.Contains(lower, "draft"):
				return 2
			default:
				return 3
			}
		}
		ri, rj := rank(candidates[i]), rank(candidates[j])
		if ri != rj {
			return ri < rj
		}
		return candidates[i] < candidates[j]
	})
	if len(candidates) == 0 {
		return "", fmt.Errorf("llama.cpp draft must be a GGUF file or a directory containing one: %s", path)
	}
	return candidates[0], nil
}
