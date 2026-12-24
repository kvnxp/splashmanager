# Fix: logs audit — unbounded line growth, poll timer leak, unrecorded refusals

## Goal
Close the latent bugs found auditing the request-log path: the
text-line list grew without bound, each Logs visit leaked a poll
interval (the view factory re-runs per navigation), the 2xx status
filter swallowed in-flight rows, model-load refusals (503) never
reached the ring, non-generation POSTs recorded 0 request bytes, and
a panic mid-proxy could strand a ⏰ record forever.

## Subtasks
- [x] 1. Frontend caps and filters (`logs.ts`)
      Cap `shown` + DOM at 2000 lines in `append` (empty-state
      placeholder removed on first real line); 2xx filter excludes
      in-flight (status 0); `/v1/models/<id>` classifies as models.
- [x] 2. Single poll timer (`logs.ts`)
      Module-level interval delegating to the active view (mirrors
      `activeAppend`) instead of one `setInterval` per factory call.
- [x] 3. In-flight modal message (`logs.ts`)
      A still-running record's empty Response shows "⏰ still in
      flight" instead of the capture-off hint.
- [x] 4. Record load refusals + sizes + panic guard (`routerd.go`)
      `proxyLogged`: begin the ring record before `awaitModel` so
      503 refusals are recorded; `ReqBytes` falls back to
      ContentLength for non-generation POSTs; a deferred `finish`
      ends the record (502) if the proxy panics. Tests:
      refusal recorded, non-gen POST bytes recorded.
- [x] 5. Verify and ship
      `go build ./...`, `go vet ./...`, `CGO_ENABLED=0 go test
      ./routerd/`, `npm run typecheck`, `npm run build:web`; version
      bump; commit; push to `dev`; swap the running daemon.