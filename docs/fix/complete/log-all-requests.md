# Fix: log every request — all methods, all paths

## Goal
The first pass (task `all-api-requests-log`, completed) recorded only the
API surface. The user asked for **all** requests: every HTTP method
(POST, GET, …) and every route/path. Extend the router's request ring to a
single top-level capture point covering the whole router, without letting
the app's own continuous polling flush the ring.

## Subtasks
- [x] 1. Single top-level capture wrapper
      Add `recordAll` in `app/routerd/routerd.go`, wired outside the auth
      wrapper (`recordAll(authed(mux()))`): records every request — any
      method, any path — with method, path, status, duration, sizes and
      opt-in truncated bodies. Excluded: `/health` and `/logs/*` (the app
      polls both continuously; recording them would flush the ring).
      `/v1/*` generation flows keep their in-flight begin/end pair from
      `proxyLogged` (Dashboard live banner); `GET /v1/models` is recorded
      by the wrapper. Revert the scattered per-handler recording added in
      the first pass (authed refusal, no-engine 503, utility paths,
      appModels) so each request is recorded exactly once.
- [x] 2. Raise the ring capacity
      `reqRingCap` 500 → 2000 (web UI, RPC bridge and assets now flow
      through too); matching client-side cap and settings wording in
      `app/src/views/logs.ts`.
- [x] 3. Tests
      `TestWebAndBridgePathsRecorded` in `app/routerd/routerd_test.go`:
      `/`, `/assets/app.js`, `POST /rpc`, `/ready` recorded with method +
      path; `/health` and `/logs/requests` (even answering 200) not
      recorded. Existing capture tests kept green via the wrapper.
- [x] 4. Docs, bindings and wording
      Package doc comment in `routerd.go`, `RequestRecord`/`LogRequests`/
      `APIRequests` comments in `app/splash/client.go`, Logs view
      empty-state/toast/labels, `src/mygo.ts` regenerated, router row in
      `docs/architecture.md` updated.
- [x] 5. Verify and ship
      `go build`/`go vet`/`go test ./routerd/`, `npm run generate`,
      `npm run build:web`, `npm run typecheck` green; live probe with a
      throwaway router on :18080 confirmed `/`, `/assets/x.js`, `POST
      /rpc`, `/ready`, refused `/v1/models` and `/status` recorded while
      `/health` stayed out; version bump and push to `dev`.