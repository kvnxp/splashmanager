# Task: Keep the SSD cache under the app data dir by default

## Goal
With stock settings the engine keeps its SSD cache (up to 32 GiB) in the system temp dir (`/var/folders/.../T/`). The engine has no flag to relocate its *temporary* cache — `--cache-dir` requires `--persistent-cache` (serve_options.py:1167) — so the only way to keep the cache inside `~/splashmanager` is to default the app to `--persistent-cache` + `--cache-dir ~/splashmanager/cache`.

## Subtasks
- [x] 1. `buildServeArgs`: treat an unset `persistent_cache` as "on" (app default) and pass `--cache-dir ~/splashmanager/cache` by default; explicit "off" still means no flags (engine temp dir). Guard: `max_cache_disk=0` forces the default off (the engine refuses persistent without the SSD cache).
      File: `app/splash/process.go`.
- [x] 2. General settings: update the Persistent cache / Cache dir row descriptions and default labels to state the engine constraint (off → system temp, not relocatable).
      File: `app/src/views/settings.ts`.
- [x] 3. Tests for `buildServeArgs` cache cases (default, explicit off, off + max_cache_disk 0, custom dir).
      File: `app/splash/process_test.go`.
- [x] 4. Verify: `go test ./...`, `bun run typecheck`, `bun run build`; the launch `$` argv shows `--persistent-cache on --cache-dir …/splashmanager/cache`.
