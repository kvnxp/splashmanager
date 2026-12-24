# Task: Log every API request, not just /v1/* generation calls

## Goal
The Logs view's "requests" source must show **all** requests that are
consulted through the API port, not only the `/v1/*` generation paths that
happen to flow through the router's `proxyLogged`. Live probes against the
running router (port 8080) proved the gap: `GET /v1/models`, `GET /models`,
`GET /status`, and 401-refused calls never land in the request ring, so a
user watching the log cannot see most of what the API actually receives.

## Use-case analysis
- **API client debugging** — clients list models before generating
  (`GET /v1/models`); those calls must appear like any other request.
- **Error triage** — refused calls (401 bad key) and "no engine" 503s are
  requests too; they must be visible to diagnose integration failures.
- **Engine utility endpoints** — `/status`, `/metrics`, `/tokenize`,
  `/apply-template` and any other engine API path are queried through the
  API port and belong in the log.
- **Ring hygiene** — the `/health` and `/ready` liveness probes are NOT
  logged: the app polls `/health` every ~10 s, and recording probes would
  flush the bounded 500-record ring in ~80 minutes, evicting the real
  requests the log exists for. The `/logs/*` endpoints (the ring's own
  plumbing, polled every 3 s by the Logs view) are likewise not logged.
- **Dashboard untouched** — the live-request banner pairs in-flight
  (status 0) ring records with the engine's active requests; only
  generation requests get an in-flight phase. Simple records are appended
  once, already finished.

## Subtasks
- [x] 1. Router (`app/routerd/routerd.go`): record every API-surface
      request in the ring — 401 refusals of API paths in `authed`,
      `GET /models` + `GET /v1/models` in `appModels`, the engine utility
      paths (`/status`, `/metrics`, `/tokenize`, `/apply-template`, …) and
      the no-engine 503 in `handle` — via a shared `recordFinished` helper
      (single completed record; response bodies captured only when
      `CaptureBodies` is on). Keep `proxyLogged`'s in-flight pattern for
      generation paths. Update the package/route/type comments.
- [x] 2. App & UI: endpoint filter maps `/models` to the "models" bucket
      (`src/views/logs.ts`); wording updated where it claimed "/v1/*"
      (logs.ts placeholder + log-settings modal, `splash/client.go` doc
      comments, `RequestRecord` Go doc) and `src/mygo.ts` regenerated.
- [x] 3. Tests (`app/routerd/routerd_test.go`): 401 recorded for API paths
      and skipped for `/logs/*`; engine utility path recorded with status
      and response bytes; no-engine 503 recorded; `appModels` recorded
      (with body capture when enabled).
- [x] 4. Docs: `docs/architecture.md` router row mentions the request ring
      and what it captures.
- [x] 5. Verify: `go build ./...`, `go vet ./...`, `go test ./routerd/...`,
      `npm run typecheck`, `npm run build:web`; live probe against the
      running router (models list + refused call appear in `/logs/requests`).
      Note: `TestCacheStatsAndClear` in `splash` fails identically on a clean
      tree — pre-existing and unrelated. Live probe used a second router
      instance on port 18080 (temp state, real engine): `/v1/models`,
      `/models`, `/status` and a bad-key 401 all landed in the ring with
      status/bytes/body (16 KB cap); `/health` stayed out.