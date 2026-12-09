# Fix: completed downloads must clear history without deleting files

## Goal
Prevent the Downloads view from deleting downloaded model files when the user
only wants to dismiss a completed download notification. Model deletion belongs
to the Models view.

## Subtasks
- [x] 1. Completed download rows use a Clear action that removes only the
      persisted download-history job and partial files, never the model files.
- [x] 2. Keep Cancel for queued/downloading, Retry/Clear for failed/cancelled,
      and retain DeleteDownload only for an explicit model-deletion workflow.
- [x] 3. Add regression coverage for clearing completed/cancelled/failed jobs
      and preserving downloaded files.
- [x] 4. Run Go tests and frontend typecheck/build.
