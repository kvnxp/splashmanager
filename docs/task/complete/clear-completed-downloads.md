# Task: Clear completed downloads from the downloads panel

## Goal
The downloads history only offers per-job Clear, so completed entries accumulate forever. Add a **Clear completed** action to the downloads section header (both the floating titlebar panel and the Downloads view): it removes every `done` job from the history in one go — active, paused, failed and cancelled jobs stay, and downloaded files stay on disk exactly like the per-job Clear. The button only appears when at least one completed download exists and reports how many were removed. Small change → placeholder `1.4.0` → `1.5.0`.

## Subtasks
- [x] 1. Manager method (`app/splash/dlmanager.go`)
      `ClearCompletedDownloads() int`: lock, filter out every `DLDone` job, persist once, return the removed count (0 = no-op, no save).
- [x] 2. API + frontend binding (`app/splash/downloads.go`, `app/src/mygo.ts`)
      `API.ClearCompletedDownloads() (int, error)` mirroring the other download actions (nil-manager guard) + `clearCompletedDownloads` TS binding.
- [x] 3. Panel button (`app/src/views/downloads.ts`)
      In `jobsSection`'s header row (visible with or without the "Downloads" title, so both hosts get it): right-aligned **Clear completed** button rendered only when a `done` job exists; on click it calls the API and toasts the removed count; the existing poll refresh re-renders the list.
- [x] 4. Test (`app/splash/downloads_test.go`)
      Mixed-status jobs: only `done` jobs are removed, the count matches, a second clear returns 0, and non-done jobs are untouched.
- [x] 5. Bump the version
      Placeholder `1.4.0` → `1.5.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 6. Verify and close the task
      `go vet` + targeted Go tests, `npm run typecheck` + `npm run build:web` (bundle contains the new strings), move this file to `docs/task/complete/`, commit and push to `dev`.
