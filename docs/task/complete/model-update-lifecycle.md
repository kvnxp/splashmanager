# Task: model update lifecycle in the list (progress, badge clearing)

## Goal
The update flow had inconsistent states across its lifecycle. Use
cases audited end to end (check → badge → modal → picker download →
completion), gaps found vs already-correct behavior:

Already correct: check resolves/stamps revisions; completion stamps
provider+revision and clears the DB flag (`recordDownloadedRevision`);
failed/cancelled downloads keep the flag; the repo picker shows
on-disk files; the global poll toasts on finish.

Gaps to fix here:
1. No progress in the Models list while an update downloads — the
   user must switch to Downloads to see anything happening.
2. The Update button stays after a successful update until the next
   manual check (in-memory map entry never pruned).
3. The persisted `update_available` flag is never read back: after
   an app restart the badge/button vanish until the next check.
4. The modal proving "already latest" leaves the badge in the DB.
5. Clicking Update gives no loading feedback while the detail fetch
   (trees + commits) runs.
6. Check for updates can resolve/stamp a folder while a download is
   writing it (half-updated revision stamped).
7. Updating a currently-loaded (served) model gives no restart hint.

## Subtasks
- [x] 1. Backend: `ClearModelUpdate` API + active-download guard in
      `CheckModelUpdates` (skip resolve/compare for models a job is
      writing; preserve recorded availability) + tests.
      `app/splash/downloads.go`, `downloads_test.go`.
- [x] 2. Frontend plumbing: `state.downloads` fed by the global poll
      (`app/src/state.ts`, `app/src/app.ts`); export `jobProgress`
      (`downloads.ts`). Seed `modelUpdates` from persisted
      `update_available` flags on list load; prune entries whose
      download finished (`models.ts`).
- [x] 3. Frontend UX: per-row download progress while a job writes
      the model (Updating/Downloading/Queued/Paused + bar, actions
      suppressed); Update button loading state during the detail
      fetch; modal clears the badge when already latest and notes
      the restart requirement for served models (`models.ts`).
- [x] 4. Verify and ship: `go build ./...`, `go vet ./...`,
      `go test ./...`, `npm run typecheck`, `npm run build:web`;
      bump placeholder 1.34.0 → 1.35.0 (config + README; 1.34.0 is
      released) and push `dev`.
