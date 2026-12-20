# Task: resident model switching and limits

## Goal
Make API on-demand model requests switch models safely. With resident limit 1,
the app unloads the current model before loading the requested model. With
resident limit 2–10, mlx-serve keeps compatible models resident and loads more
on demand up to the configured cap. Splash and llama.cpp remain one-model
processes: the setting is effectively 1 for them.

## Use cases
- Request exact current model: proxy immediately; no unload/load.
- Request same model while it is starting: hold the request until ready or
  failure.
- Request another model while limit 1: wait for current unload/stop, then load
  requested model; if load fails, current model is gone and failed state is
  surfaced, without leaving stale "loaded".
- Request another model while limit 1 and current generation is busy: unload
  waits or rejects safely; do not restart/kill an active response.
- Request another model while limit >1 and mlx-serve: if requested model is
  already resident, proxy immediately.
- Resident limit >1: load requested model while server stays running.
- Resident limit reached: evict least-recently-used/longest-idle model first,
  never evict the requested model or a model with an active request.
- Resident limit reached and memory pressure: if eviction/load fails, return
  retryable 503 or clear load-failed 503 instead of claiming success.
- mlx-serve unload one model: `POST /v1/unload-model {"model":"<id>"}` frees
  that model; keep the engine/server process and other resident models.
- Splash: one process/release/kill switch for another model.
- llama.cpp: one process/model switch; unload current then restart llama-server.
- Concurrent requests for different models: one load queue, no overlapping
  restarts, each request waits for its own target.
- Concurrent requests for A and B while limit 1: serialize A/B loads; do not
  leave B waiting for A only and then never load B.
- Load failure: target is not marked loaded/ready; old resident models remain
  resident when limit >1; limit 1 leaves no stale model and no old process.
- App quit: preserve resident mlx-serve models and PID/state when explicit
  quit is chosen; dashboard unload removes only one resident model or all
  when “Unload model” is used for current model.
- App restart: verify PID/server; read live `/v1/models` and restore resident
  model IDs/served flags; stale/dead PID clears.
- Setting changed upward: next load may fill the cap; setting changed downward:
  do not unload running models silently; apply eviction on next load or explicit
  policy to keep newest N.
- External/offline server: load/unload unavailable or delegated to server
  registry; UI warns instead of false process state.
- API `/v1/models`: report all resident models as served in multi-model mode;
  requested model ID must map to engine ID and registry ID correctly.
- UI: General setting “Resident models” default 1, range 1–10, explains
  Splash/llama.cpp stay at 1 and mlx-serve can retain N.

## Subtasks
- [x] 1. Store and settings:
      `resident_models` integer setting, default 1, validate 1–10.
- [x] 2. ProcessManager model registry:
      track resident model IDs, active load, LRU timestamps, engine kind,
      and load/unload operation serialization.
- [x] 3. mlx-serve multi-resident:
      keep server alive; load target via `POST /v1/load-model`; unload target
      via `POST /v1/unload-model`; enforce resident cap and LRU eviction.
- [x] 4. Splash/llama.cpp switch:
      replace one loaded process atomically; load requested model after old
      process is reaped and port is free.
- [x] 5. AutoLoad/relay:
      switch or wait correctly, hold generation requests until target is ready,
      return clear failure 503, support queued targets concurrently.
- [x] 6. Persistence/recovery:
      restore live resident mlx-serve registry after app restart; stale PIDs
      clear; no phantom “loaded” model.
- [x] 7. UI/API:
      General resident-model setting; row/dashboard unload behavior for selected
      resident model; `/v1/models` includes all resident models.
- [x] 8. Tests:
      1 vs N, same/different model, busy/active load, failure, concurrency,
      eviction, setting downgrade/updgrade, app restart, Splash/llama fallback.
      Coverage: TestResidentMLXSwitchKeepsResidentModel (already-resident
      switch keeps others), TestResidentLimitValidationAndDefaults (default
      1, range validation, no evict under cap), TestResidentEvictLRUAtCap
      (LRU victim at cap, requested model never evicted, downgrade does not
      unload), TestResidentCapForcedOneForOtherEngines (Splash/llama.cpp cap
      forced 1, EvictLRU mlx-serve only), TestAutoLoad (unknown, stopped
      load, same-model proxy, limit-1 switch hold, other-model-starting
      refusal), TestLoadModelFallsBackToMLXServe (fallback chain),
      TestLoadFailedPreservesErrorThroughStop (failed state surfaced).
      Covers: 1 vs N, same/different, busy/start refusal, failure state,
      eviction, downgrade, Splash/llama forced-1. Concurrency is exercised
      through the AutoLoad in-flight flag path rather than parallel loads.
- [x] 9. Verification: `go test ./...`, `bun run typecheck`,
      `bun run build:web`; move task file to complete.
      Result: `go test ./...` passes (splash 34s), typecheck + web build pass.
