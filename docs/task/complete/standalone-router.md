# Task: Standalone background router decoupled from the app

## Goal

The API surface (OpenAI `/v1/*`, Anthropic `/v1/messages`, `/models`,
`/health`, `/ready`) must survive app quit while an engine is running.
Today the relay (`app/apiserver`) lives inside the MyGo app process, so
closing the app kills port 8080 even though the engine keeps serving.
Split a minimal standalone Go router out of the app: it owns the API port,
runs in the background, and is governed by one rule — the router stays
alive while an engine is active; when no engine is active, quitting the
app also stops the router. The web is decoupled: `GET /` proxies to the
Vite dev server when it runs, otherwise 404.

## Current state (analysis)

- `app/apiserver/server.go` — embedded relay: streams `/v1/*` +
  `/v1/messages` to the engine base (`splash_base`), serves the built UI
  at `/`, plus `/rpc` + `/events` bridge for remote browsers. Dies with
  the app process.
- `app/main.go` — `OnBeforeQuit` only sets `quitting`; the engine is
  deliberately left running (own process group, `engine_pid` persisted,
  `process.go:1085/1123`). `splash_base` is persisted in SQLite
  (`process.go:1277`), so the engine URL is discoverable without the app.
- Consequence today: engine alive, API port dead after quit.

## Design

```
splashrouter (standalone Go binary, detached process group)
  owns api_port (default 8080)
  ├─ POST /v1/chat/completions|completions|responses|messages → streaming proxy → engine
  ├─ GET  /v1/models|/models|/health|/ready                    → proxy/fallback
  ├─ GET  / → proxy to Vite dev URL when reachable, else 404
  └─ Bearer auth (api_key, same semantics as today)

app (MyGo window keeps its in-process bridge — no change there)
  ├─ writes ~/splashmanager/router.json on engine lifecycle changes
  │    {engine_base, api_key, port, addrs, dev_url, engine_alive, router_pid}
  ├─ spawns splashrouter detached (Setpgid), re-spawns if missing
  └─ on quit: engine active → leave router; no engine → kill router
```

Rules the router honors without the app:
- No auto-load (loading engines is the app's job); no engine → `503
  model_not_served` + `Retry-After` (same shape as today).
- Profile injection + model-id rewrite (`local/<id>` / engine-id mapping)
  move to the router, reading the SQLite store read-only (WAL allows
  concurrent readers) — or are dropped in v1 if out of scope (decision
  recorded in subtask 2).

## Subtasks

- [x] 1. Router config/state contract
      Define `~/splashmanager/router.json` (atomic write + mtime polling
      in the router): engine base URL, api_key, port, extra addrs, Vite
      dev URL, engine-alive flag, router pid. App writes it on engine
      start/stop and on Settings changes affecting the API.
      Done: `app/routerstate/routerstate.go` — `State` (`engine_base`,
      `engine_alive`, `loaded_model`, `engine_id`, `api_key`, `port`,
      `addrs`, `dev_url`, `app_pid`, `updated_at`), atomic
      temp+rename `Write`/`WriteTo`, `Read`/`ReadFrom`. (The design's
      `router_pid` field became `app_pid` — the exit rule keys on the
      writer's liveness, and the app tracks its own child pid.)

- [x] 2. Standalone `splashrouter` binary
      New `cmd/splashrouter` (no mygo, no UI embed): listener on
      api_port (+ extra addrs), Bearer auth with dialect-shaped 401s,
      streaming ReverseProxy (FlushInterval 50ms) for `/v1/*` and
      `/v1/messages`, `/models` + `/health` + `/ready`, model-id rewrite
      and profile injection read-only from SQLite (or v1 drop, decided
      here), `GET /` → Vite dev proxy when reachable else 404 JSON.
      Watches `router.json`; exits when engine-alive clears and the app
      is gone (grace window).
      Done: `app/cmd/splashrouter/main.go` (single file). Decision
      recorded: profile injection + model-id rewrite are KEPT (not
      dropped) — the router opens the SQLite store read-only
      (`file:…?mode=ro`) and replicates `applyProfile` (assignment →
      default → `__none` sentinel; Anthropic dialect limited to
      temperature/top_p/top_k) plus the rewrite (loaded model +
      `engine_id` → engine id, else `local/<id>`). `/health` is public
      (carries the `X-Splashrouter: splashrouter` marker the app uses to
      adopt a leftover router); everything else auths with the live key
      from the state. State re-read every second (mtime); port/addrs
      changes rebind listeners. Exit rule: writing `app_pid` dead AND
      engine `/health` failing 3 probes in a row (engine probed directly
      since the app may be dead) → exit; ~10 s in practice. Verified
      against a stub echo engine: `/health`, 404 `/` without Vite,
      streaming proxy, model rewrite, port rebind, exit rule.

- [x] 3. App integration + lifecycle
      `app/main.go` / `splash` service: spawn the router detached
      (Setpgid, like the engine), persist its pid, keep it in sync with
      `router.json` on engine start/stop. `OnBeforeQuit`: engine active
      → router stays; no engine → kill router before exit. Remove the
      web-UI routes (`/`, `/rpc`, `/events`, assets) from the embedded
      relay or repoint it to an internal port so it never collides with
      the router's 8080.
      Done: `app/splash/routerctl.go` — `RouterCtl` (`EnsureRunning`
      adopt-or-spawn, `Sync` state write on change, `StopIfIdle` quit
      rule), `Service.EngineRunning` (persisted `engine_pid` +
      `isSplashProcess`). Binary resolution: `router_path` setting →
      `./bin/splashrouter` → `<DataDir>/bin` → PATH; missing binary is
      logged, not fatal. `main.go`: `EnsureRunning` + `SetRouterSync`
      after relay start, `Sync` on every poll tick (2 s),
      `StopIfIdle` in `OnBeforeQuit`; settings mutations that must
      rebind immediately (`SetAPIKey`, `SetAPIPort`, `AddInterface`,
      `RemoveInterface`) call `svc.syncRouter()`. The embedded relay
      was repointed, not stripped: it now listens on `ui_port`
      (default 8090) keeping web UI + RPC + load-on-demand proxy, so it
      never collides with the router's 8080. `APIConfig` reports
      `api_port` (the router's port) to the UI. `start.sh` builds
      `bin/splashrouter` before starting the dev servers.

- [x] 4. Verification
      `go build ./...`, `go vet`, `go test ./...` in `app/`; manual check:
      load a model, quit the app, `curl 127.0.0.1:8080/v1/chat/completions`
      still streams; quit with no engine → port free.
      Done: `go build ./...`, `go vet ./...`, `go test ./...` all green.
      Binary-level manual check against a stub engine (python echo
      server): `/health` 200 + marker (no auth), `/` → 404 without Vite,
      `GET /foo` proxied, `POST /v1/chat/completions` rewritten
      (`local/<id>` / engine-id), 401 without Bearer, port rebind on
      state change (18080 → 18081), self-exit ~10 s after (dead app pid
      + dead engine). The full app-level flow (load a real model, quit
      the GUI, curl 8080) is left to the next `./start.sh` run.

- [x] 5. Docs
      Update `docs/architecture.md` (apiserver row + process diagram) and
      `docs/server.md` if it describes the relay. Move this file to
      `docs/task/complete/` when done.
      Done: `docs/architecture.md` — apiserver row updated (ui_port
      8090) + new `app/cmd/splashrouter/` row. `docs/server.md` describes
      the upstream Python server, not the relay — untouched.