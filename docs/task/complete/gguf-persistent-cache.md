# Task: Persistent cache for GGUF engines (llama.cpp and mlx-serve)

## Goal
The `splash serve` path already enables the engine's persistent cache by
default (`--persistent-cache --cache-dir <DataDir>/cache/<model>`), but the
two other GGUF-capable launch paths lose all prefix/KV cache state on every
restart. This task adds persistent caching to both:

- llama.cpp standalone (`launchLlamaCpp`): idle slots already snapshot into
  the prompt cache (llama.cpp default), but that cache is RAM-only. Passing
  `--slots --slot-save-path <dir>` persists slot state to disk and enables
  the app's session save/restore actions (`API.SaveSlot`/`RestoreSlot` over
  `GET/POST /slots`). Make it default-on per model (opt-out), under a
  per-model subfolder of the app data dir, so the session library and
  KV-state persistence work out of the box.
- mlx-serve (`launchMLXServe`, GGUF via embedded engines or `--mlx-gguf`):
  the prefix cache is RAM-only unless `--prefix-cache-disk <size>` is passed,
  which adds the SSD tier that persists under `~/.mlx-serve/kv-cache`. Map
  new option keys (`prefix_cache_disk`, `shutdown_persist_secs`) and default
  the SSD tier on (4G) unless the user turns it off, so cached prompt
  prefixes survive restarts.

## Subtasks
- [x] 1. llama.cpp: default-on slot state persistence
      In `app/splash/engine_launch.go` `launchLlamaCpp`: pass
      `--slots --slot-save-path <DataDir>/slots/<modelCacheDirName(modelID)>`
      unless `llama_slots_save` is explicitly `"off"`. Keep the existing
      explicit-on behavior working; the directory is created at launch.
      Files: `app/splash/engine_launch.go`, tests in
      `app/splash/engine_launch_test.go`.
- [x] 2. mlx-serve: prefix cache SSD tier, default on
      In `launchMLXServe`: map `prefix_cache_disk` → `--prefix-cache-disk`
      and `shutdown_persist_secs` → `--shutdown-persist-secs`; when the user
      has not set `prefix_cache_disk`, default it to `4G` (SSD tier persists
      the prefix cache under `~/.mlx-serve/kv-cache`); `0`/`off` disables.
      Files: `app/splash/engine_launch.go`, tests.
- [x] 3. Settings UI toggles
      `app/src/views/settings.ts`: llama.cpp tab — reword the Slot
      save/restore toggle to reflect default-on; MLX-serve tab — add a
      "Prefix cache disk" size input.
- [x] 4. Docs
      Update `docs/architecture.md` rows for `engine_launch.go` and
      `sessions.go` to describe the new default persistence behavior.
- [x] 5. Verification
      `go build ./...`, `go test ./...`, `go vet ./...` in `app/`; web
      build if the toolchain is available.