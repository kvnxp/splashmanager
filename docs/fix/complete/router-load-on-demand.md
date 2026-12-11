# Fix: Router load-on-demand for /v1/* generation requests

## Goal
The public API port (the standalone router) answered 404/503 for generation
requests naming a registered but unloaded model, while the embedded relay
(load-on-demand via `svc.AutoLoad`, waiting up to 15 min) served them.
Clients on the public port lost model auto-loading. The router must mirror
the relay: delegate the load decision to the app through the relay's RPC
bridge, hold the request while the model loads, and degrade to today's
behavior when the app is unreachable.

Observed failure (request log):
- 404 · 0.03s — engine did not know the model; no load was triggered
- 503 · 0.00s ×4 — engine restarting for a manual model switch
- 503 · 7.8s ×2 — engine up but still loading

## Subtasks
- [x] 1. App: `API.AutoLoad(modelID) AutoLoadResult` wrapping
      `svc.AutoLoad` (Served/Retry/Reason) so the router can ask the app
      through the relay's Bearer-authed RPC bridge; regenerate `src/mygo.ts`.
- [x] 2. Router: `awaitModel` in the /v1/* generation path — poll
      `API.AutoLoad` once per second (15 min cap, `Retry-After: 10` while
      retrying, 503 `model_not_served: <reason>` otherwise); app unreachable
      → proxy as before.
- [x] 3. Verify: go build/vet/test green (3 new awaitModel tests against a
      fake RPC server: served immediately, waits through loading with the
      1 s polls, falls through on RPC failure), typecheck green, router
      binary rebuilt and redeployed; live probe with the loaded model:
      200 · 118 ms through the graceful path.