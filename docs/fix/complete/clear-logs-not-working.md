# Fix: Clear logs does not clear

## Goal
Pressing "Clear logs" in the Logs view must actually empty what is displayed —
for every source — and stay empty (except for genuinely new lines/requests).
Causes found by tracing the whole chain (button → mygo binding → Go API →
router HTTP → ring; and button → DOM → `logbuf`):

- Text sources (`all`/`app`/`engine`/`downloads`): `clearLogs` only wiped the
  DOM and the local `shown` slice. The Go `logbuf` ring was never cleared (it
  has no clear at all), so any `init()` — source-tab switch or view remount —
  resurrected everything via `RecentLogs`, and live lines kept streaming in.
- Requests source: the POST to the router was fire-and-forget with a silent
  `catch`, and the local list was wiped optimistically. Any failure (router
  down/rebinding, key rotation window, timeout, stale adopted router without
  the endpoint) was invisible, and the next 3 s poll wholesale-adopted the
  router's ring again — everything came back. A poll already in flight when
  the button was pressed also overwrote the wipe.
- Router side: `recordFinished` appends unconditionally, so requests that
  started before the clear and finished after it (long-lived `/events` SSE in
  browser mode, utility proxies, the browser-mode `/rpc` clear call itself)
  re-entered the ring after the clear.
- Adoption: `adoptExisting` accepts any leftover router by its `/health`
  marker alone, so a daemon spawned by an older app build keeps serving
  forever (it survives app quit while an engine runs) and never picks up
  router fixes.
- No feedback ever: success and failure were both silent.

Verified live against the running router: `POST /logs/requests/clear` with
the settings key returns 200 and empties the ring — the server side works;
the failures are in the layers above it.

## Subtasks
- [x] 1. Backend text-log clear
      `logbuf.Buffer.Clear()` empties the ring (subscribers keep working);
      `API.ClearLogs()` in `app/splash/client.go` calls it; regenerate
      `src/mygo.ts` bindings.
- [x] 2. Router clear epoch
      `app/routerd/routerd.go`: a `clearEpoch` counter bumped by
      `clearRequests`; `recordAll`/`authed`/`handle` capture the epoch when a
      request starts and `recordFinished` drops completions from before a
      clear instead of re-appending them. Add ring/epoch tests.
- [x] 3. Frontend clear behavior
      `app/src/views/logs.ts`: `clearLogs` awaits both clears; on failure it
      Toasts and keeps the list; on success it wipes locally and shows the
      empty placeholder (text) / re-polls once (requests). `pollRequests`
      gets a single-flight guard and a generation check so a poll started
      before the clear cannot resurrect the wiped list.
- [x] 4. Stale adopted router auto-swap
      Router `/health` advertises a build ID (`debug.ReadBuildInfo`
      vcs revision+modified); `adoptExisting` rejects a leftover whose build
      differs from this binary's, kills the listener pid on the API port
      (found via `lsof`), and lets the normal spawn path replace it. A
      header-less leftover also counts as stale when this build has an ID
      (a same-binary daemon always sends one); only an ID-less app adopts
      blindly.
- [x] 5. Verify and ship
      Focused tests (logbuf clear, `API.ClearLogs`, router epoch);
      `go build ./...`, `go vet ./...`, `go test ./...`,
      `npm run typecheck`, `npm run build:web`; architecture doc touch;
      version bump 1.33.0 → 1.34.0 (config + README); commit and push `dev`.
