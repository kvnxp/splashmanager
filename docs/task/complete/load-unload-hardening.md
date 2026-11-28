# Task: load/unload use-case hardening

## Goal
Trace every model load/unload use case against the code and fix the real
defects found (engine lifecycle around app exit, port selection on model
switch, supervisor failure counting).

## Use cases traced
- Load from stopped; load while another load is running (switch);
  load while loaded (same/other model); unload while loading (cancel);
  unload while ready; unload when nothing is running; double unload;
  engine crash during load; engine crash after ready; app quit with the
  engine running; app crash/kill (orphan engine); port already taken by an
  external process; generation during load (relay 503); unload during a
  generation (409 ignored, hard kill); idle_release (weights released,
  engine alive — unload still works).

## Subtasks
- [x] 1. Stop the engine when the app quits
      `main.go` had no exit cleanup: ⌘Q (or a crash) left the engine
      orphaned — holding its port and the model's weights — and the next
      load started a **second** engine on a new port.
      `mygo.App.OnBeforeQuit` now calls `API().UnloadModel()`
      (synchronous; stop() is a hard kill, so it is fast even on
      `SessionEnding`).
- [x] 2. Reuse the configured port on model switch
      `LoadModel` probed the port **before** stopping the previous engine,
      so a switch always saw the port busy and drifted to port+1 (persisted
      in `splash_base` forever). Now: stop first, then probe.
- [x] 3. Wait for the reap before probing the port
      SIGKILL is async: the free-port probe could still see the dying
      socket as busy. `run()` closes a per-run `deadCh` when it reaps;
      `LoadModel` waits on the previous run's `deadCh` (3 s cap) after
      `stop()`.
- [x] 4. Consecutive-failure semantics for the supervisor
      `run()`'s failure counter accumulated for the whole load's lifetime:
      a model that served for hours was quarantined after 2 sporadic
      crashes. A crash that follows a `ready` state now resets the counter
      (the counter is for back-to-back launch failures).

## Verification
- `TestRunResetsFailuresAfterReady` (fake engine that dies each run; the
  supervisor must reach a third run when each crash followed a ready state).
- E2E mock: load → ⌘Q → engine process gone, port free; clean switch →
  both runs on port 8000, no `splash_base` drift, one process; full
  `go test ./...` green.

## Not changed (deliberate)
- UnloadModel's soft `Release` before the hard kill: harmless (no-op when
  offline), kept.
- `idle_release` (engine releases weights while idle): the engine
  re-restores on demand; the app's "ready" state stays correct.
- External process holding the configured port: still port+1 with a log
  line — the app cannot tell an external server from an orphan; orphans
  are now prevented at the source (subtask 1).
