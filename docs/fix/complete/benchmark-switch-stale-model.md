# Fix: benchmark after engine switch uses the stale poll snapshot

## Goal
Fix the bug where, after switching models across engines (e.g. a splash-served
model → an mlx-serve model), the first benchmark test never reaches the
engine: the model loads ("mlx-serve model loaded" in Logs) but the test waits
for a response or fails with "no model served", nothing appears in the Logs
view, and re-running the test seconds later works.

## Root cause
`API.Benchmark`/`runBenchmarkTask` read `svc.model`, a snapshot refreshed
only by the 2 s poll loop, while the frontend starts the test as soon as
`AutoLoad` reports served (process-manager based). Right after an engine
switch the snapshot is still:

- empty (the poll Health check fails against the dying old engine) →
  "no model served — load one first", request never sent; or
- the previous model → `EngineModelID` finds no mapping (`pm.loadID`
  mismatch) and the request goes out with the old model name, which the
  new engine never answers (60 s timeout).

A retry works because the poll caught up by then. Benchmark failures also
never reached the Logs view, so there was no trace of what happened.

## Subtasks
- [x] 1. Resolve the benchmark target from the process manager
      `app/splash/benchmark.go`: new `servedModel()` helper — when
      `pm.Status() == "ready"`, use `pm.Serving()` (the served registry id);
      otherwise fall back to the `svc.model` poll snapshot. Both
      `Benchmark` and `runBenchmarkTask` use it.
- [x] 2. Log benchmark failures to the app Logs view
      `app/splash/benchmark.go`: new `pushBenchmarkLog()`; `Benchmark` logs
      the no-model error and every per-request failure (`benchmark <id>: …`)
      via `svc.logs`.
- [x] 3. Regression test for the post-switch race
      `app/splash/benchmark_test.go`: `TestBenchmarkAfterEngineSwitch` —
      empty poll snapshot + pm ready on an mlx-serve model → the request
      must go out with the engine's own model id. `testBenchmarkService`
      now sets `pm.status = "ready"` (realistic state).
- [x] 4. Verify
      `go test ./splash/` ok (36.4 s), `bun run typecheck` clean,
      `bun run build` ok (SplashManager.app 16.7 MB + dmg 5.2 MB). App
      restart deferred: the running engine serves the active session.