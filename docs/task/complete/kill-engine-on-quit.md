# Task: The engine dies with the app

## Goal
A model loaded through the app must not outlive the app: quitting the app
kills the engine process, and an engine left behind by a crashed or
force-killed session is reclaimed on the next start.

## Subtasks
- [x] 1. Persist the engine PID and kill it on stop
      In `app/splash/process.go`: after the launcher starts, persist its PID
      (the process-group id, `Setpgid`) in the `engine_pid` setting.
      `stop()` also kills the persisted group (covers a process not yet
      exposed in `p.cmd`) and clears the setting; the supervisor's defer
      clears it when the process exits normally (only if it still matches).
- [x] 2. Reclaim an orphaned engine at startup
      New `ProcessManager.killOrphanEngine()` (called from
      `Service.SetStore`): read the persisted PID, verify via `ps` that the
      process is a splash launcher/engine (a recycled PID belonging to
      another program is only cleared, never killed), SIGKILL its group and
      clear the setting. This is the fallback for crash/force-quit sessions.
- [x] 3. Tray Quit actually quits
      `mygo.App.Exit(0)` terminates the process "without emitting quit
      events", so the tray Quit never ran the unload. `app/main.go`: the
      tray Quit now calls `mygo.App.Quit()` (fires OnBeforeQuit → unload),
      and the window OnClose only hides the window while the app is not
      quitting (its unconditional PreventDefault would cancel the quit).
- [x] 4. Tests
      `app/splash/process_test.go`: a run() persists engine_pid and stop()
      kills the process and clears the setting; killOrphanEngine kills a
      live process whose command contains "splash" and never kills an
      unrelated one. `go build ./...` + `go test ./...` green.
