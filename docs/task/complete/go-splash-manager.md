# Task: Go (MyGo) desktop app to manage Splash

## Goal
Build a desktop app in **Go using MyGo** (github.com/egoist/mygo) that manages a running Splash server. The window shows an **HTML UI** (MyGo web view / page, `URL` or embedded page, with Go↔JS bindings), organized like React: **reusable components and well-organized views** (components folder, views folder, shared primitives — no framework build step unless later justified; use plain ES modules / Web Components or a tiny component layer).

The first screen (Dashboard) shows real-time metrics from the Splash engine via its HTTP endpoints (exact payloads confirmed during implementation). Left sidebar menu: **Dashboard, Models, Logs, Integrations, Settings** (Logs included from the start; Integrations/Settings are placeholders for now). Focus now: Models — list, load/unload, folder configuration modal, model detail modal.

**Core architecture fact**: from the moment the app opens, it also runs an embedded **HTTP server** (Go) exposing **OpenAI- and Anthropic-compatible API endpoints** that relay to the managed Splash server. From launch: API endpoints available; `/models` lists the models registered in the app (from the SQLite database — the app's persistent store, created at app data dir on first run). In Settings, a **API submenu** lets the user set the API key required to access these endpoints (empty = auth disabled). Configuration (folders, API key, per-model overrides, scanned models, served state) lives in SQLite.

### Splash facts the design relies on (from docs)
- Splash has **no load/unload HTTP API** today (documented weakness #3). The official app switches models by restarting the server process.
- `GET /status` → full snapshot (capabilities, caches, latency, lanes…). Official app polls every 2 s.
- `GET /metrics` → Prometheus text format.
- `GET /v1/models` → model list (registered-but-not-served models appear with `"served": false`).
- `POST /v1/memory/release` → frees engine weights while idle (409 if busy) — lightweight "unload".
- One server process = one model; switching = restart `splash serve --model <dir> …`.
- The app can either launch the server process itself (full lifecycle control) or connect to an external running server (URL-only mode, degraded actions).

### Out of scope for now (do not build yet)
- Chat UI, integrations screen, full settings screen, download management.

---

## Subtasks

- [x] 1. Project skeleton (MyGo app, HTML UI shell, sidebar, Go bindings)
      `mygo init` project `splashmanager` (Go module, MyGo window showing an embedded HTML page). HTML structure organized React-style: `ui/components/` (reusable primitives: Button, Badge, Modal, Card, SidebarItem, StatusDot…), `ui/views/` (one file per screen: dashboard.js, models.js…), shared CSS design tokens file, plain ES modules (no bundler). Left sidebar with menu items; title-bar area right side shows connection status (host:port, online/offline dot). Go side: `SplashClient` (net/http wrapper) for `/health`, `/ready`, `/status`, `/v1/models`, `/metrics`, plus a poll loop (2 s) that pushes state to the UI via MyGo bindings/events. Integrations/Settings views are stubs. Expected result: app opens, sidebar navigates between views, UI shows whether the Splash server is reachable (live from Go).

- [x] 2. Dashboard: real-time metrics view
      View fed by Go's poll loop. Type the `/status` JSON (capabilities, caches, latency, lanes, model, context, warming/loading progress) into Go structs, expose through bindings as one state object; components render metric cards (served model, context/lanes usage, KV cache, requests in flight, load progress). Parse `/metrics` (Prometheus text) for counters not in the snapshot. Confirm exact fields the engine actually emits on the running Splash and adjust structs. Expected result: dashboard shows live values that visibly change while requests run.

- [x] 3. Models section: list view
      Sources of truth, in order: (a) models found in the configured folders on disk (Go scans, reads `config.json`/GGUF headers for name, family, quant, size), (b) `GET /v1/models` for served/registered state. Each row: name, family, quant, disk size, status badge (not loaded / loading / loaded / warming). Gear button at the right of the title-bar area (Models view) opens the folders modal (subtask 5). Expected result: user sees every model in his folders and which one Splash has loaded.

- [x] 4. Models section: load / unload actions
      No Splash load/unload HTTP API exists, so SplashManager manages the server process (preferred mode): load = spawn/restart `splash serve --model <dir> [--options]` with restart-on-failure and backoff (pattern from docs); unload = terminate the process, trying the soft path `POST /v1/memory/release` first (409 if busy → surface it). Track transitions loading → warming (`/status`) → loaded. External-server (URL-only) mode: disable load/unload with an explanatory note. Expected result: clicking a model loads it; unload frees it; UI shows transitions live.

- [x] 5. Model folders configuration modal (gear button)
      Modal (HTML component) listing configured model directories. Add folder (Go: native folder picker or manual path input), remove, set default. Persist in the app's **SQLite database** (`modernc.org/sqlite` pure-Go driver — no CGO) at the app data dir, created on first run: tables for `folders`, `models`, `settings` (key/value), per-model overrides. The list feeds the disk scan in subtask 3. Expected result: folders persist across restarts (SQLite) and the models list rescans after changes.

- [x] 6. Model detail modal (click a model row)
      Modal/sheet with the model's details and personalization: full name, family, quant, parameters/config from the model's `config.json`/GGUF metadata (read on disk by Go), folder path, disk size, per-model serve-option overrides (mapped to `serve_options.py` flags: context length, sampling defaults, quant choice, etc.), and Load/Unload actions (subtask 4). Overrides persist per model in SQLite and are applied as server flags when SplashManager launches the server. Expected result: user can inspect a model and launch it with custom options.

- [x] 7. Embedded API server (OpenAI/Anthropic compatible) + API key + /models
      Go HTTP server started automatically when the app opens (configurable port, stored in SQLite; default e.g. 8080). Endpoints, mirroring Splash's own surface (docs/api.md):
      - `GET /models` (+ `GET /v1/models` OpenAI shape) → models registered in the app's SQLite database (name, family, quant, served state, aliases).
      - `POST /v1/chat/completions`, `POST /v1/completions` (OpenAI Chat/Completions shapes, SSE streaming) and `POST /v1/messages` (Anthropic Messages shape) → relayed to the managed Splash server (`/v1/chat/completions`, `/v1/completions`, `/v1/messages`), converting minimal dialect differences only where needed; errors surfaced with each API's error shape (OpenAI `error.code`, Anthropic `not_found_error` style, per docs/api.md).
      - `GET /health`, `/ready`.
      - Auth: `Authorization: Bearer <key>`; the key is set in Settings → API submenu (view with key input, generate button, show/copy, save to SQLite; empty key = auth off, matching Splash behavior). Middleware rejects wrong keys with 401 in each dialect's error shape.
      - If no model is served: `503 model_not_served`-style response with `Retry-After` (pattern from docs). If the server process is external, relay straight to its URL.
      Structure the server code React-clean too: `server/` package with router, handlers per dialect, auth middleware, SQLite-backed model registry — mirrored files in the HTML UI (`ui/views/settings.js` API submenu uses components). Expected result: with the app open, `curl` with the key can list models and chat-complete against the served model from an OpenAI/Anthropic client pointed at the app.

- [x] 8. Settings section: API submenu
      "Settings" sidebar view with submenus (sections): **API** first — enable/disable auth, set/regenerate API key, port and host of the embedded server, copy-ready base URLs (`http://127.0.0.1:<port>/v1` OpenAI, root Anthropic) shown for clients. Values persist in SQLite; changing port restarts the embedded server. Other submenus are placeholders for later. Expected result: user manages the API key and endpoint settings from the UI.

- [x] 9. Logs section (sidebar) + process console
      New sidebar item **Logs** (between Models and Integrations): live console of everything the app runs — `splash serve` stdout/stderr streamed into the view (Monaco-style code panel or simple pre component), app's own event log (spawn/restart/crash/exit reasons from the supervisor), and the embedded API server's request log (method, path, status, duration) with a filter/toggle per source. Ring buffer in Go + push via bindings; searchable; copy button. Expected result: when a model fails to start or a request fails, the user can see why in the Logs view.

- [x] 10. Models ↔ API integration
      The API server's `/models` registry is fed by the Models section: scanning folders (subtask 3) upserts models into SQLite; load/unload (subtask 4) updates each model's served state so `/models` and `/v1/models` always reflect reality. Optional aliasing per model (a short name clients can use as `model`). Expected result: model lifecycle changes are instantly visible through the API.

- [x] 11. Polish + validation
      Error handling (server down, port conflict, refused configuration — Splash refuses unservable `--max-context`; surface `serve_record` states PORT/CONFIGURATION/MODEL/INTERNAL), empty states, loading states, toasts for action results. Test manually against a real running Splash server, and test the embedded API from OpenAI/Anthropic SDK clients. Update `docs/architecture.md` and add structure documentation for SplashManager (Go app + embedded server + HTML UI layout + SQLite schema). Expected result: the in-scope screens work end-to-end against the real server, and API clients work against the embedded server.

---

## Notes for later (future subtasks)
- **Completion note**: all subtasks above were built and verified (compile, typecheck, dev run, relay live smoke). Known gaps to iterate on: engine output tailing is buffer-poll approximated (not streamed line-by-line); relay request log lacks status codes/durations; auth key tested only with auth off; no request-history/usage stats; folder picker uses manual path input (no NSOpenPanel equivalent wired).
- Integrations view: client examples, API key display, connection docs.
- Settings submenus (sidebar): **API** (port, key), **Engine** (splash binary path), **Network** (Splash URL, ping test; persisted `splash_base`). Beyond these: server launch flags, logging, start-at-login, menu/tray.
- Streaming model status over SSE to the dashboard instead of 2 s polling.
- More API endpoints later (Responses API, /tokenize, judgments) mirroring Splash's docs/api.md.
- Model downloads from Hugging Face (search, quant selection per docs/quants.md, progress).
- Chat playground to test the loaded model.
