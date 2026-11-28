# Task: Serve the app UI on the API relay (root URL)

## Goal
`http://<host>:<api_port>/` (loopback or any enabled interface) shows the same page the app window renders, in a browser. The relay already is the router; the page needs a network bridge standing in for the in-process mygo host bridge (calls → `POST /rpc`, events → `GET /events` SSE), authed with the same API key.

## Subtasks
- [x] 1. Embed the built frontend into apiserver (`go:embed all:ui` + `ui/.keep`; `build:web` copies `dist/` → `apiserver/ui/`) and serve the shell public: `GET /` with `Accept: text/html` → index.html with the shim injected, `GET /assets/`, `GET /shim.js`. Non-browser traffic keeps proxying to the engine.
- [x] 2. Reflection RPC: `POST /rpc` (authed) dispatches `"<Type>.<Method>"` into the registered Go API value (`API.*` — the exact names the page already uses); JSON args/returns; errors as `{ok:false,error}`.
- [x] 3. SSE fan-out: `GET /events` (authed via Bearer or `?key=`) streams `splashState` and `logLine` events; main.go feeds the hub from the poll loop and the log buffer.
- [x] 4. Public `GET /auth` → `{required}` so the page knows to ask for the key; browser shim (`src/web/shim.ts`, second vite entry → `dist/shim.js`) installs `globalThis.mygo` only when the host hasn't, implements `call/callWith/on/once/channel/locale/dir/preferences/windowActive/window`, key login overlay, SSE subscription.
- [x] 5. Fix pre-existing `main.go` bug found during verification: the `WhenReady` callback returns right away, so the `defer cancel()` / `defer logs.Unsubscribe()` inside it killed the poll context and the window log stream ~2s after launch. Context and log subscriptions moved to main scope (live until app exit); window-bound goroutines stay in the callback.
- [x] 6. Verify: `go test ./...`, `bun run typecheck`, `bun run build`; probe the built binary: `/` (browser Accept) serves the UI with shim, `/assets/*` + `/shim.js` 200, `POST /rpc` dispatches `API.*`, key auth (401 / Bearer / `?key=`) on `/rpc` and `/events`, and `/events` streams `splashState` every 2s.
