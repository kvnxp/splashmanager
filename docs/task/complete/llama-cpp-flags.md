# Task: llama.cpp model flags

## Goal
Surface llama.cpp's launch-time levers as per-model options in the model
modal (visible only when the model's engine resolves to llama.cpp), each
mapping onto its llama-server flag. Defaults stay honest: a field back at
Default removes its key and the arg is omitted, so llama.cpp's own default
applies. Flag names verified against the installed llama-b12902 `--help`.

## Subtasks
- [x] 1. Backend arg mapping (`app/splash/engine_launch.go`)
      Extend `launchLlamaCpp` with the 12 new override keys (per-model flag
      or general launch option, same `stringDefault` precedence as the
      existing keys): `llama_flash_attn` (`-fa on|off`), `llama_swa_full`
      (`--swa-full`), `llama_gpu_layers` (`-ngl N|all`), `llama_cpu_moe`
      (`--cpu-moe`), `llama_n_cpu_moe` (`--n-cpu-moe N`),
      `llama_batch_size` (`-b N`), `llama_ubatch_size` (`-ub N`),
      `llama_kv_unified` (`-kvu` / `--no-kvu`), `llama_kv_unified_per_slot`
      (`--kv-unified-per-slot N`), `llama_cache_ram` (`--cache-ram N`),
      `llama_load_mode` (`-lm <mode>`), `llama_threads` (`-t N`),
      `llama_keep` (`--keep N`).
- [x] 2. Launch test
      New `TestLaunchLlamaCppFlags` in `app/splash/engine_launch_test.go`:
      every key lands on its exact arg, and an empty flag set omits them.
- [x] 3. Modal fields (`app/src/views/models.ts`)
      choiceField per key (Default = engine default), rows with
      `data-field` in the Serve options grid after Parallel sequences,
      wired through `collectFlags`/`SERVE_FIELDS` (auto-save + dirty
      restart-required flow), shown/hidden by `updateVisibility` when the
      effective engine is llama.cpp. Tips describe what each flag does.
- [x] 4. Verify + docs
      `go build ./... && go vet ./... && go test ./... -timeout 180s`,
      `npx tsc --noEmit`, `bun run build:web`; update the
      `docs/architecture.md` row for `launchLlamaCpp`; move this file to
      `docs/task/complete/`.
