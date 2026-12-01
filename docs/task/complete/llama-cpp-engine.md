# Task: llama.cpp as a third engine

## Goal
Download/install llama.cpp (llama-server) and add it to the engine list —
selectable per model (Settings → Engine tabs gain a llama.cpp tab; the model
modal's Engine select gains llama.cpp; GGUF models can pin it).

## Facts (verified live against the release source)
- Release assets: `llama-b<NNNNN>-bin-macos-arm64.tar.gz` (~17 MB) at
  `https://github.com/ggml-org/llama.cpp/releases/download/<tag>/<asset>`;
  `releases/latest` (v1.1.0) has NO binaries — the version picker must walk
  `/releases?per_page=N` and take the newest tag WITH a macos-arm64 asset.
- Archive: top folder `llama-b<NNNNN>/` with `llama-server` + dylibs at the
  top level → after strip-components-1 the binary sits at `<version>/llama-server`.
- llama-server loads the model AT STARTUP (`--model <gguf file>`, no
  load-model API); `--alias <id>` makes `/v1/models` report the app's id
  (readiness via the poll loop works unchanged); `/health` exists.

## Subtasks
- [x] 1. Engine kind `llama-cpp` ("llama.cpp"): EngineKinds + EngineOrder
      (splash → mlx-serve → llama-cpp), kindNamespace, bin helpers
      (`engines/llama-cpp/current/llama-server`, splash_path fallback when it
      names llama-server).
- [x] 2. Engine manager: latest version (asset walk), web install (release
      asset download), archive install/browse, apply/remove — kind-aware.
- [x] 3. Launch plan `launchLlamaCpp`: `llama-server --host 127.0.0.1
      --port <p> --model <gguf file> --alias <modelID> [-c ctx]
      [--cache-type-k/v q8_0|q4_0] [-np seqs] --metrics --no-webui`; GGUF
      file resolution inside the model dir (standalone first, else first
      shard); readiness via alias.
- [x] 4. Integration: per-model Engine select gains llama.cpp; modal
      visibility (kv_quant row also for llama.cpp, mapped to
      --cache-type-k/v); Settings → Engine gains the llama.cpp tab
      (install + options); dashboard placeholder for the kind.
- [x] 5. Tests (kinds/order/argv/asset-pick); verify (build, tests, tsc);
      docs rows + task file → `docs/task/complete/`.
