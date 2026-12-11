# Fix: Router serves the built UI in production (relay fallback)

## Goal
In production (no Vite dev server running) the router answered 404 for every
web path because it only proxied the web to the Vite dev server. The app's
embedded relay serves the built frontend on ui_port (default 8090); the
router must fall back to it so the public API port serves API + web in
production too, keeping the single-port contract.

## Subtasks
- [x] 1. Web paths fall back to the relay (ui_port, default 8090) when the
      Vite dev server is unreachable, instead of 404. Extract a relayBase()
      helper shared with the bridge paths.
- [x] 2. Update the router header and handle doc comments to describe the
      Vite → relay fallback.
- [x] 3. Verify: go build/vet/test green; rebuild bin/splashrouter; live
      probes confirm the fallback replaces the bare 404 and the built UI is
      served through the router when the app runs.