# Task: Model load progress, visible loaded state, working unload

## Follow-up fix (2026-11-28): progress/Cancel invisible during load
The progress row and Cancel were gated on `serving` = the engine already
serving the model (`state.model`), but the engine is **offline** while the
model loads — so the row never rendered and there was no way to cancel or
unload mid-load. Fix:
- New `API.ProcessServing()` (exposes `ProcessManager.Serving()`/loadID) —
  the model id the process is (re)starting, available while offline.
- `main.ts` pumps it into `state.procModel`; `models.ts` now treats
  "serving" as `state.model === m.id || state.procModel === m.id`
  (`servingOrLoading`), so the progress bar + Cancel, the starting badge
  and Retry render from the process state, not the engine's served state.
- E2E against the mock (offline until load finishes): during the load
  window `procStatus=starting` + `procModel=<id>` + progress
  loading→warming 5/5 while `online=false`; after ready the served state
  takes over; unload → `stopped` + `procModel=""`.

## Goal
Loading a model must show live progress (parsed from the engine's own log lines), a loaded model must show "loaded" + an Unload button, and pressing Load on an already-served model must not spawn a second engine instance. Root causes: (1) the engine names served models `local/<id>` while the registry uses `<id>` — all served/serving matches in the UI fail; (2) `pm.status` never reaches `"ready"`; (3) `stop()` kills only the launcher, the engine child orphans and keeps its port; (4) no progress feedback.

## Subtasks
- [x] 1. Strip the `local/` prefix in `poll()` (client.go) so `s.model`, the pushed `models[].id`, and `syncServed` all match the registry id.
      File: `app/splash/client.go`.
- [x] 2. Ready transition: `markReady()` in the poll loop flips the process to `"ready"` when the engine reports the requested model served; `stop()` explicitly sets `"stopped"`.
      Files: `app/splash/client.go`, `app/splash/process.go`.
- [x] 3. Kill the whole process group (launcher + engine child) so unload/relaunch never orphans an engine holding the port: `SysProcAttr{Setpgid: true}` + `syscall.Kill(-pid)`.
      File: `app/splash/process.go`.
- [x] 4. Parse load progress from engine log lines in `streamLogs` (`Loading ·` → loading, `Weights loaded in` → warming, `Warming up · N of M steps` → step/steps, `Ready ·` → ready; tolerate the launcher's `HH:MM:SS ` prefix). Expose via `API.LoadProgress()` and regenerate bindings.
      Files: `app/splash/process.go`, `app/splash/client.go`, `app/src/mygo.ts`.
- [x] 5. UI: model row shows stage + progress bar (deterministic during warmup, indeterminate before) + Cancel while starting; Unload appears once served (fixes the invisible unload); `main.ts`/`state.ts` carry `loadProgress`; minimal `.progress` CSS.
      Files: `app/src/views/models.ts`, `app/src/main.ts`, `app/src/state.ts`, `app/src/style.css`.
- [x] 6. Verify: `go test ./...`, `bun run typecheck`, `bun run build`.
