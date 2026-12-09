# Task: keep the engine running after app close

## Goal
Closing SplashManager must leave the active engine process running. Reopening
the app must verify the persisted engine PID, restore loaded-model state and
the dashboard, and allow Unload from the dashboard. Crashes, stale PIDs, and
failed/unusable engines must not leave stale UI or block a later load.

## Subtasks
- [x] 1. Persist active runtime metadata (PID, model ID, engine kind) when a
      load starts and clear it only on successful unload/engine exit.
- [x] 2. Replace startup orphan killing with PID/health-based recovery:
      dead or recycled PIDs are cleared; live supported engines are attached
      and restore ready/model state; mlx-serve may resume load-by-path.
- [x] 3. Change explicit app quit/window shutdown behavior so it never unloads
      or kills a healthy running engine. App window close remains hide-only.
- [x] 4. Add Dashboard Unload control for ready or recovering engines, with
      refresh/error handling and no stale action after unload.
- [x] 5. Add Go tests for live recovery, stale/dead PID cleanup, unrelated PID
      safety, explicit unload, and model/engine state persistence.
- [x] 6. Run Go tests, typecheck/build, then move this task to
      docs/task/complete.
