# Fix: Router web proxy — browser bridge via 8080

## Goal

The router (port 8080) proxies the web at `/` to Vite, but in a regular
browser the Vite page is dead: it depends on `globalThis.mygo`, which only
the MyGo window injects. The web bridge shim (`shim.js` → `/rpc` + `/events`
+ `/auth`) exists only in the embedded relay (ui_port 8090). Make the
router serve the full browser experience on the single API port: inject the
shim into Vite HTML responses and proxy the bridge paths to the relay.

## Subtasks

- [x] 1. State contract: add `ui_port` to `routerstate.State`; the app
      writes it (setting `ui_port`, default 8090) so the router knows where
      the relay lives.
- [x] 2. Router: bridge paths `/rpc`, `/events`, `/auth`, `/shim.js` proxy
      to `127.0.0.1:<ui_port>` (relay enforces its own Bearer auth on
      `/rpc` and `/events`; the shim's login overlay handles the 401).
      Vite HTML responses get `<script src="/shim.js"></script>` injected
      before `</head>` (ModifyResponse rewrite + Content-Length fix).
- [x] 3. Verification: `go build/vet/test`; live check — `GET /` HTML
      contains the shim tag, `/shim.js` 200, `/rpc` with Bearer answers,
      `/events?key=` streams; the app window (real bridge) unaffected.
- [x] 4. Docs: update the `app/cmd/splashrouter/` row in
      `docs/architecture.md`; move this file to `docs/fix/complete/`.