# Fix: Failed load blocks model deletion forever

## Goal
After a load fails, the model can never be deleted: `DeleteModel` refuses with "is being served — unload it before deleting" because the guard compares `Serving()` (the loadID) without the load status, and failure paths deliberately keep loadID set (the UI shows the failure against that model; `TestStopClearsFailureAndLoadProgress` asserts stop() retains it). Make the delete guard status-aware — only a starting/ready load (or a live mlx-serve resident) counts as serving — and clear the stale load state once the model is gone. Small fix → placeholder `1.3.0` → `1.4.0`.

## Subtasks
- [x] 1. Status-aware serving predicate (`app/splash/process.go`)
      `IsServing(id)`: true when loadID == id and status is `starting`/`ready`, or when id is a resident of a ready mlx-serve engine. `failed`/`stopped` loads keep their loadID for the UI but no longer count as serving. Add `ForgetModel(id)` clearing loadID (when it matches) and the resident entry.
- [x] 2. Use it in the delete guard (`app/splash/client.go`)
      `DeleteModel` refuses only when `IsServing(id)`; after the registry row and overrides are deleted, call `ForgetModel(id)` so no stale failed-load state survives the model.
- [x] 3. Tests (`app/splash/process_test.go`)
      `IsServing` matrix: failed/stopped with matching loadID → false (the reported bug), starting/ready → true, mlx resident while ready → true, resident after failure → false; `ForgetModel` clears only the matching loadID/resident.
- [x] 4. Bump the version
      Placeholder `1.3.0` → `1.4.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 5. Verify and close the fix
      `go vet` + targeted Go tests (new + process/delete-adjacent suites), move this file to `docs/fix/complete/`, commit and push to `dev`.
