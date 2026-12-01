# Fix: surface load errors and unstick the Load button

## Goal
When a load fails (mlx-serve load-by-path in particular) the UI must show the
real error in a dialog, and the Load action must never stay stuck: the
failed state must be visible (Retry) instead of racing through stopped.

## Subtasks
- [x] 1. `loadFailed` carries the real error text into `lastErr`/`tried`,
      and the failed status stays visible across the handoff's stop window
      (`app/splash/process.go`).
- [x] 2. The row watcher treats a fast stopped-with-recorded-error as a
      failure (shows the modal) and drops the artificial 120 s cap so long
      loads keep watching (`app/src/views/models.ts`).
- [x] 3. The detail modal's Load button goes through the same watcher flow.
- [x] 4. Verify (build, tests, tsc) and move the fix file to
      `docs/fix/complete/`.
