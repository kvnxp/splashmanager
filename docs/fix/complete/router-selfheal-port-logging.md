# Fix: Router self-heal in production + API port logging

## Goal
Two gaps exposed when the user's production app could not reach the API page:

1. **Router cannot be respawned from a production app.** `RouterCtl.resolveBin`
   only looks in `cwd/bin`, `<DataDir>/bin`, and PATH. A production `.app`
   bundle has none of those, so once the router exits (e.g. after
   "Exit complete" kills the engine), the app logs "splashrouter binary not
   found" and the API port stays dead until manual intervention.
2. **No log visibility of the API port.** The app log never states which port
   the API serves on, and port changes (Settings → API) are silent.

## Subtasks
- [x] 1. Self-exec router mode: move the daemon from `cmd/splashrouter`
      (package main) into an importable `routerd` package; the app binary
      re-execs itself with `--splashrouter` to run the daemon, and
      `RouterCtl.spawn` uses `os.Executable()` instead of the file search.
      The standalone `bin/splashrouter` binary keeps working as a thin
      wrapper. Works from dev and production bundles alike.
- [x] 2. API port logging: the adopt/spawn log lines carry the API port
      ("API on port N"), and `API.SetAPIPort` logs every change
      ("API port changed: X → Y") in the app log.
- [x] 3. Verify: `go build ./...`, `go vet ./...`, `go test ./...`,
      typecheck; manually run the built binary with `--splashrouter` and
      probe `/health`.