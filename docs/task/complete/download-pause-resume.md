# Task: Pause / Resume button for downloads

## Goal
Downloads can only be Cancelled while running; resuming afterwards goes through Retry, which reads as a restart. Add a real Pause/Resume flow: **Pause** stops a queued/downloading job into a new `paused` state (partials kept on disk, no `FinishedAt`), and **Resume** requeues it so the existing HTTP Range logic continues from the `.part` bytes (completed files skip). Paused jobs stay paused across app restarts; Cancel from paused still works and lands in `cancelled` (Retry/Clear as today).

## Subtasks
- [x] 1. Add paused state to the download manager (`app/splash/dlmanager.go`)
      New `DLPaused` status; `PauseDownload` (queued → paused; downloading → paused + cancel the run), `ResumeDownload` (paused → queued + wake worker); the run loop lands on `paused` instead of `cancelled` when paused mid-download; `CancelDownload` also accepts `paused`. Paused is not normalized on load, so it survives restarts.
- [x] 2. Expose Pause/Resume over the API and regenerate bindings
      `PauseDownload`/`ResumeDownload` wrappers in `app/splash/downloads.go` following the Cancel/Retry pattern; regenerate `app/src/mygo.ts` with `bun run generate` (do not hand-edit).
- [x] 3. Add Pause/Resume buttons to the downloads view (`app/src/views/downloads.ts`)
      Pause next to Cancel while queued/downloading; Resume (+ Cancel) while paused; `paused` badge tone, side bytes and progress bar shown while paused.
- [x] 4. Test pause/resume and bump the version
      Add `TestDownloadPauseAndResume` next to `TestDownloadCancelAndRetry` (pause mid-download keeps the partial, resume completes byte-for-byte, resume on a done job errors). Bump the placeholder `0.2.0` → `0.3.0` (small change, tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 5. Verify and close the task
      `go vet` + targeted `go test` for the download manager, typecheck/build the web app, move this file to `docs/task/complete/`, then commit and push to `dev`.
