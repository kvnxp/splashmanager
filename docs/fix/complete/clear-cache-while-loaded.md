# Fix: Clear cache enabled while a model is loaded

## Goal
The Clear cache button stays enabled (and the clear succeeds) while the
engine is loaded; cache files are unlinked and the engine recreates what it
needs.

## Subtasks
- [x] 1. Backend (`app/splash/client.go`)
      `ClearCache` no longer refuses while the process manager reports
      "starting"/"ready"; it always clears the app-managed cache roots.
- [x] 2. Test (`app/splash/client_test.go`)
      `TestCacheStatsAndClear` now expects the clear to succeed with the
      process status "ready".
- [x] 3. UI (`app/src/views/dashboard.ts`)
      The Clear button is never disabled; the confirmation dialog dropped the
      "Unload the model first" line.
- [x] 4. Verify
      `go test ./splash/ ./apiserver/`, `gofmt` clean on touched files,
      `bun run typecheck`, `bun run build:web`, `bun run build`.