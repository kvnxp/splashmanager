# Fix: release diagnostics and Logs coverage

## Goal
Surface actionable network and engine-install diagnostics instead of generic offline/install status text.

## Subtasks
- [x] 1. Log release checks, HTTP status, timeout, and install lifecycle phases with exact errors.
- [x] 2. Expose a persistent release-check error per engine kind so the UI can show why it is offline.
- [x] 3. Ensure engine download, extraction, launch, custom runner, and process exit failures remain visible in Logs.
- [x] 4. Add focused tests and verify Go tests plus the frontend build.
