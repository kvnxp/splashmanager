# Task: Engine fallback chain

## Goal
A load that fails on one engine hands off to the next instead of dying:
preferred engine (per-model override → default) first, then the remaining
engines in canonical order (splash → mlx-serve; llama.cpp etc. append later).
An engine that is not installed is skipped; if the whole chain is exhausted
the load fails with a per-engine error summary.

## Subtasks
- [x] 1. Chain definition: `EngineOrder()`/`EngineChain(preferred)` in
      `app/splash/engine_kind.go`.
- [x] 2. Per-kind binary resolution: `engineBinPath(kind)` — splash uses
      `splash_path`; mlx-serve uses the configured path when it points at an
      mlx-serve binary, else the managed install
      (`~/splashmanager/engines/mlx-serve/current/mlx-serve`).
- [x] 3. Process manager: pending load state + `startChain` walking the
      chain (resolution skips logged), `launchPlan` installing an attempt,
      per-attempt dead channel, and the two give-up points in `run()` handing
      off to the next engine instead of failing (`app/splash/process.go`).
- [x] 4. Tests: fallback after repeated splash failures lands on mlx-serve;
      exhausted chain fails with the summary; run() callsites updated.
- [x] 5. Verify (build, tests, tsc) + docs row + move the task file to
      `docs/task/complete/`.
