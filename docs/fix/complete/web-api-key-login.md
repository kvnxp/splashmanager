# Fix: web UI API key login

## Goal
Make the browser login for a protected relay validate the API key before
storing it, surface an incorrect-key error instead of reopening a dead
overlay, and keep `/auth` and `/rpc` behavior consistent.

## Subtasks
- [x] 1. Verify entered key against `/auth` or `/rpc` before storing it.
- [x] 2. Wrong key: keep login open, show inline error, do not overwrite or
      retain the previous valid session key.
- [x] 3. Session key mismatch: clear stale `sm_key` when verification fails
      and prompt again.
- [x] 4. Add web shim tests for correct key, wrong key, no auth, stale key,
      and Enter/Cancel behavior.
- [x] 5. Run tests/build and move this fix to complete.
