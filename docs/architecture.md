# Splash — Architecture & Project Structure

## SplashManager (this repo)

An improved-replica manager for Splash: a Go/MyGo desktop app. Source: `app/`
(web template: TypeScript frontend on Vite, MyGo window). Task plan:
`docs/task/go-splash-manager.md`.

| Piece | Role |
|---|---|
| `app/main.go` | App entry: SQLite open, poll loop, relay start, bindings, events (`splashState`, `logLine`) |
| `app/splash/client.go` | `SplashClient` (Splash HTTP: `/health`, `/status`, `/v1/models`, `/v1/memory/release`), 2 s poll loop → `SplashState`; bound JSON-safe `API` |
| `app/splash/engine_launch.go` | Per-kind launch argv builders: MLX-serve accepts model-specific `--prefill-chunk` and `--ple-gpu` overrides, while engine-wide MLX options remain in Settings — the prefix cache gets an SSD tier by default (`--prefix-cache-disk 4GB`; `prefix_cache_disk=0/off` disables, a size like `8G` sets the budget — stored sizes are normalized to mlx-serve's `<n>{KB,MB,GB}` grammar at launch (`normalizeMLXSize`); `shutdown_persist_secs` maps to `--shutdown-persist-secs`) so cached prompt prefixes survive engine restarts; `launchLlamaCpp` serves a GGUF at startup (`--model <gguf> --alias <modelID> --metrics --no-webui`) with per-model/launch-option flags mapped to llama-server args — ctx (`-c`), KV quant (`--cache-type-k/v` q8_0/q4_0), slots (`-np`), plus the llama.cpp levers `llama_flash_attn` (`-fa`), `llama_swa_full`, `llama_gpu_layers` (`-ngl`), `llama_cpu_moe`/`llama_n_cpu_moe` (`--cpu-moe`/`--n-cpu-moe`), batch/ubatch (`-b`/`-ub`), unified KV (`-kvu`/`--no-kvu`, `--kv-unified-per-slot`), cache RAM cap (`--cache-ram`), load mode (`-lm`), threads (`-t`), keep (`--keep`) — flag names verified against llama-b12902; Default (unset key) omits the arg so llama.cpp's own default applies; engine-level llama.cpp options (Settings → Engine → llama.cpp, `llama_options` JSON merged into the launch options next to the mlx-serve ones) ride the same precedence: `--slots --slot-save-path <DataDir>/slots/<model>` (default on so slot KV state and prompt prefixes survive restarts — the session library reads the running model's directory via the `slot_save_dir` setting; an explicit `llama_slots_save=off` drops it), `--no-cont-batching`, `--context-shift`, `--no-warmup`, `--jinja`/`--chat-template`, `--threads-http`, `--log-verbosity`, `--api-key` (the poller client carries the bearer key across base switches; the relay forwards client auth headers to the engine), `--no-cache-idle-slots`; per-model llama.cpp additions: draft model (shared `draft_path` → `--model-draft <gguf>` via `resolveLlamaDraft`; the spec type comes from `draftKind` on the name: DFlash2 → `draft-dflash2`, DFlash → `draft-dflash`, DSpark → `draft-dspark`, other → `draft-simple`; an explicit `llama_spec_type` wins; a DSpark draft is never passed to mlx-serve or Splash), `--spec-draft-n-max`, `--mmproj`/`--no-mmproj`, `-nkvo`, `-tb`, `--swa-checkpoints`, `--defrag-thold`, `--cache-reuse`, `--ctx-checkpoints`, `--lora[-scaled]` (comma lists), `--control-vector`, `--override-tensor`; the dashboard banner offers a session quick-restore row (saved sessions → first idle slot) |
| `app/splash/engine_metrics.go` | Engine metrics for the native engines: `parseProm` Prometheus text parser + `llamaMetricsFrom` mapping llama.cpp's `llamacpp:*` series (verified against llama-b12902) onto `LlamaMetrics`; `API.LlamaMetrics` polls llama-server's `/metrics` (Prometheus, enabled via `--metrics`) on the port the app already knows; engine RSS via `ps` of the persisted `engine_pid`; dashboard renders llama.cpp sections (decode avg tok/s, prefill, spec-decode acceptance in Performance, live prefill/decode + last request in Requests, RSS, prompt cache hit rate). Note: llama.cpp's `tokens_predicted_*` counters only move when a request finishes, so the live decode rate comes from the log parser, not these counters |
| `app/splash/dlmanager.go` | Background model download manager: persisted JSON queue (`downloads.json` in the data dir; an interrupted download re-queues and resumes), one job at a time, per-file HTTP Range resume from `.part` files, LFS sha256 verification (mismatch deletes the corrupt file and retries), skip of complete files already on disk (a re-download only fetches what is missing) (200 response restarts the file), 3 retries per file with backoff (4xx no-retry, gated 401/403 message tells the user to accept the license + set the token), per-provider tokens (`Service.tokenFor`), disk-space preflight with 10 % headroom, `DLDone` → `rescanFolder` upsert; API `DownloadFiles/Downloads/CancelDownload/RetryDownload/ClearDownload/DeleteDownload`; downloads land in `<folder>/<org>/<repo>` at the requested revision (per-repo branch/tag/commit; defaults main/master) |
| `app/splash/downloads.go` | Provider listings: HuggingFace `/api/models` (search `?search=`, sort downloads/likes/lastModified, Link-header cursor pagination) and ModelScope dolphin search API (PUT `api/v1/dolphin/models`, Name search, page numbers, TotalCount); `ListProviderFiles` per repo (token-explicit core `listProviderFiles`); UI: Download view with search/sort/load-more, repo detail modal with smart file preselection (aux files + recommended quant group, GGUF shard families grouped), destination folder picker, and a live downloads panel (progress, speed via poll deltas, ETA, cancel/retry/clear/delete) |
| `app/splash/status.go` | Typed `/status` (docs/api.md fields) |
| `app/splash/sessions.go` | Slot sessions for llama.cpp: `API.Slots` reads the engine's live `GET /slots` (id, processing, tokens, prompt preview), `API.SaveSlot`/`RestoreSlot` POST `/slots/{id}?action=save|restore&filename=…` (slot persistence is default-on: `--slots --slot-save-path <DataDir>/slots/<model>`), and a session library over the running model's slot-save directory (the `slot_save_dir` setting recorded at launch, falling back to the legacy flat `<DataDir>/slots`; `ListSessions` newest-first, `DeleteSession`) with strict filename validation (no traversal); the Sessions view shows live slots + the saved-session library with a target-slot selector |
| `app/splash/llama_request.go` | llama.cpp per-request view, parsed from the engine's log stream in `streamLogs` (only the llama.cpp kind) — the live prefill (tokens, progress, tok/s from the `prompt processing` timing lines), the live decode (tokens + windowed `tg_3s` rate from the `n_gen` timing lines, printed every 3 s during generation), and the last finished request (prompt/eval tok counts + rates, total ms, graphs reused); the `total time` line clears the in-flight view (request done) while the Last* stats survive; `API.LlamaRequestMetrics`; the dashboard shows a live prefill/decode bar and last-request cards while llama.cpp serves |
| `app/splash/process.go` | Process supervisor: launches the engine the resolved kind picked — `splash serve --model local/<id> --model-dir … --port …` (the launcher prepares `target/`+`draft/` and spawns `serve-native` internally) or `mlx-serve serve --host 127.0.0.1 --port …` (the native binary, headless — the model loads by path via `POST /v1/load-model` once the server listens, MLX and GGUF alike with GGUF routed by `--engine auto`, the engine-side id being the loaded dir's basename which the relay maps generation requests to; a failed load stops the server and hands the load to the next engine); GGUF models default to llama.cpp when the per-model override is unset (the priority engine for GGUF; Splash also serves GGUF locally via `--model-dir` and can be pinned from the selector), the auto chain keeping splash then mlx-serve as fallback — from the per-model override (`engine`) or the general default (`engine_kind`); `launchCmd` resolves any configured path (the `splash` wrapper, `install/launcher.py`, the engine Mach-O, a runtime root dir, or a `.app` bundle) to its launcher, using the runtime's own python (venv → vendored → system 3.12–3.14, each probed); engine stdout/stderr stream line-by-line into the log sink (`io.Pipe` + scanner) with a mutex-guarded 2 KB tail ring for the load-error modal (`lastErr`); engine fallback chain — the load walks the preferred kind first (per-model override → general default), then the rest in canonical order (splash → mlx-serve; future engines append to `EngineOrder`), skipping engines that are not installed and handing off on the 2-failure give-up, failing only when the chain is exhausted (per-engine summary in the log); backoff restarts, soft unload via `/v1/memory/release`; per-model overrides + general launch options (Settings → General) → serve flags; `--cache-dir` passed with `--persistent-cache` (empty = `<DataDir>/cache`), with a per-model subfolder created inside the cache root (`modelCacheDirName` flattens the model id, e.g. `unsloth/Qwen4…` → `unsloth__Qwen4…`); the launcher's PID (its process-group id) is persisted as `engine_pid` — quit/stop kill that group, and a start reclaims an orphan left by a crashed or force-killed session |
| `app/splash/engines.go` | Engine manager: installs Splash engine releases under `~/splashmanager/engines/<version>` + a `current` symlink (layout of `engine/install-m1-smart.sh`); `LatestEngineVersion` (chip-based source: GitHub `paperniuk/splash` releases/latest on M1/M2, `incoai/splash` on M3+, 5 s budget), `InstallEngineWeb` (async download with % progress to the log, sha256 check against the published `.sha256`, tar.gz extract strip-components-1 + traversal guard, quarantine strip), `InstallEngineFromArchive`/`BrowseArchive` (native picker → local archive), `InstalledEngines`/`SetCurrentEngine`/`RemoveEngine`; installs repoint `splash_path` at `<engines>/current/engine/splash` so the app runs the engine it installed; first run (no `splash_path`) auto-installs the latest. mlx-serve installs live under `~/splashmanager/engines/mlx-serve/<version>` + a `current` symlink; kind-aware install/switch/remove/latest for both kinds (`splash` and `mlx-serve`) |
| `app/store/` | SQLite (`modernc.org/sqlite`, WAL) at `~/splashmanager/splashmanager.db` (migrated from `~/Library/Application Support/SplashManager` on first run of the new layout; the default models folder `~/splashmanager/models` is seeded when no folders are configured, and launches set `HF_HUB_CACHE=~/splashmanager/hf-cache` so downloads land there too): `folders`, `models`, `settings`, `overrides`; disk scan (MLX `config.json` + GGUF headers incl. split shards, recursive); general launch options (`launch_options` JSON KV) |
| `app/apiserver/` | Embedded relay from app start on `127.0.0.1:8090` (setting `ui_port`): the public API port belongs to the standalone router (below); this relay keeps the web UI, the RPC bridge and a load-on-demand proxy so remote browsers and the app's own tooling keep working. `GET /models` (registry, OpenAI shape), `GET /health` `/ready`, everything else proxied streaming to Splash (`httputil.ReverseProxy`, `FlushInterval 50ms`); Bearer auth (setting `api_key`, empty = off), 401 in each dialect's error shape, Splash down → `503 model_not_served` + `Retry-After`; JSON bodies on `/v1/chat/completions`, `/v1/completions`, `/v1/messages` get the model's **profile** fields injected when the client omits them (`applyProfile`: assignment → default profile → none; Anthropic dialect only gets temperature/top_p/top_k). **Web UI** (`webui.go`): `GET /` with a browser `Accept` serves the embedded built frontend (`go:embed all:ui`, filled by `build:web`) with the `shim.js` bridge injected — the same page as the app window, talking to Go over `POST /rpc` (reflection dispatch of `API.*` methods) and `GET /events` (SSE fan-out of `splashState`/`logLine`); shell public, data paths authed (`/events` also accepts `?key=` since EventSource can't set headers) |
| `app/cmd/splashrouter/` | Standalone API router (`splashrouter`, built by `start.sh` into `app/bin`): a detached Go daemon that owns the public API port (`api_port`, default 8080) and survives app quit — and any app reset during frontend development — while an engine is active. Contract = `~/splashmanager/router.json` (`app/routerstate/`, atomic write, mtime-polled every second: engine base, api_key, port, addrs (plain IPs), dev_url, ui_port, engine-alive, loaded model + engine id, app pid); the app writes it on engine lifecycle changes and settings edits (`splash/routerctl.go`). Routes: `GET /health` (public, `X-Splashrouter` marker used for adoption), `GET /ready` → engine, `GET /models` + `/v1/models` from the SQLite registry (read-only), `GET /` → Vite dev proxy when reachable (2 s-cached probe) else 404 — HTML responses get the browser bridge shim (`/shim.js`) injected so the page works in a regular browser, `/rpc` + `/events` + `/auth` + `/shim.js` → the embedded relay (`ui_port`, default 8090) which enforces its own Bearer auth (the shim's login overlay handles the 401), everything else streamed to the engine with the same model-id rewrite + profile injection as the relay. `dev_url` comes from the `vite_port` setting — the dynamic Vite port registered by `app/devport.ts` on the first dev run (trusted as-is afterwards; fallback 5173). Bearer auth (live key from state, `/health` exempt), dialect-shaped 401/503 (`model_not_served` + `Retry-After`). No auto-load (loading is the app's job). Request capture (`app/routerd/`): every request that reaches the router — every HTTP method and every path (web UI `/`, `/assets/*`, the RPC bridge `/rpc` `/events` `/auth` `/shim.js`, registry listings `/models` `/v1/models`, engine utility endpoints `/status` `/metrics` `/ready` …, generation calls — in-flight record first so the Dashboard pairs them with the engine's active requests — and refused calls: 401, no-engine 503) — lands in a bounded in-memory ring (2000 records) the Logs view reads via `GET /logs/requests` (Bearer-authed, `POST /logs/requests/clear` to empty — a clear bumps a ring epoch so requests started before it don't re-append their records when they finish); the only exceptions are `/health` and the `/logs/*` endpoints themselves (the app polls both continuously — health every ~10 s, the views every 3 s — and recording them would flush real traffic out of the ring); request/response bodies are opt-in (setting `log_request_bodies` → `capture_bodies` in the router state, 16 KB per side). Logs go to `~/splashmanager/router.log` (detached from the app's pipes). Lifecycle: the app spawns it detached (Setpgid) or adopts a leftover one (`/health` probe) — a leftover whose `X-Splashrouter-Build` health header differs from this binary's build ID is killed and replaced instead of adopted, so router fixes actually take effect, and re-spawns it within ~10 s if it dies mid-session (`EnsurePeriodic`, two-strike rule so a rebinding router isn't raced); it exits by itself when the writing app is gone AND the engine is unreachable (3 probes); on app quit with no engine the app kills what it spawned |
| `app/store/profiles.go` | Generation profiles (presets): `profiles` table (id, name, fields JSON) + CRUD, `model_profiles` assignments KV, `default_profile` setting, `ProfileForModel` resolution (`__none` sentinel = explicitly no profile), field-spec validation; bound in `splash/client.go`, UI in `src/views/profiles.ts` + model modal |
| `app/logbuf/` | Log ring buffer (2000 lines) + subscribers; sources: app, engine, api; `Clear()` empties it for the Logs view's Clear logs (`API.ClearLogs`) — the text sources display this buffer, so a UI-only wipe would resurrect on the next `RecentLogs` |
| `app/src/` | HTML UI, React-style: `ui.ts` (`h()` helper), `components/` (Card, Badge, StatusDot, Modal), `views/` (dashboard, models, logs, integrations, settings), `state.ts` + `format.ts`; sidebar: Dashboard, Models, Logs, Integrations, Settings ; dashboard uses one canonical section taxonomy for every engine (Performance → Requests → Memory → Cache → Model → System; sections omitted when the engine does not report the data, labels unified: Decode/Prefill/TTFT/Hit rate). Logs view: lists render newest first; the unified "requests" source (router ring, toggle-gated) filters by endpoint kind (chat/completions/messages/models/utility/web/rpc/other) and status, right-click adds persistent include/exclude filter rules (wildcard patterns, managed in a modal; `/rpc` bridge traffic is excluded by default), and each line opens a tabbed modal — Overview / Request (headers in + body in) / Response (headers out + body out) — with the router capturing headers and full bodies (256 MB ring budget, oldest bodies evicted first; 64 MB per-response sanity cap) when the details toggle is on; bodies are pretty-printed JSON (event streams reassembled into one merged JSON; Anthropic or OpenAI shapes, `src/sse.ts`) with a Raw checkbox to flip back to the untouched capture; the polled list endpoint is metadata-only (bodies/headers stripped — a full-body poll grew to 362 MB and its `/rpc` round-trip drove app RAM past 12 GB) and the modal fetches one record by seq (`GET /logs/request`); `/rpc` bridge bodies are never captured; Copy exports chronologically |
| `app/mygo.config.ts` | MyGo config (devUrl, frontendDist, bindings → `src/mygo.ts`) |

Models list = SQLite registry (fed by folder scans, `Models → ⚙` gear modal);
served state synced from `/v1/models` every poll. Load/Unload manage the
runtime's `splash serve` process (Splash has no load/unload HTTP API); settings
key `splash_path` accepts any runtime path — the `splash` wrapper,
`install/launcher.py`, the engine binary, the runtime root, or Splash.app.

## Splash (upstream, being replicated)

Analysis for building an improved replica. UI details live in [`ui/`](ui/README.md).

## Repo layout

| Dir | Role |
|---|---|
| `runtime/` | C++20/Obj-C++ engine: `engine/` (host process, scheduler, memory governor, KV pool, FD protocol), `model/` (weight loading, families, draft, KV), `ops/` (per-op planning/dispatch), `metal/` (backend + kernels + `abi/`), `ane/` (Neural Engine FFN handoff), `main.mm` (entry) |
| `runtime/metal/` | `abi/` headers shared host↔shader; `kernels/{shared,decode,prefill}/` production shaders; `kernels/common/` templated headers |
| `engine/` | Packaged runtime artifacts (checked in): `splash` binary, `splash.metallib`, `host-step.metallib` |
| `server/` | Python HTTP server (~12k lines): `server.py`, `backend.py`, `frontend.py`, `serve_options.py`, `protocol.py`, `dialects/` (openai, anthropic, responses, scoring), chat assets |
| `install/` | Model installer: Hub download, GGUF selection, `families.py` (model catalog), assembly paths |
| `app/` | Swift/SwiftPM macOS app (Sparkle updates) |
| `dev/` | Tooling: `Makefile`, `native.mk`, `tools/` (package.py, package_app.py, build_config.py…), `tests/` (~64 server test files + native engine tests), `benchmarks/` |
| `docs/` | api.md, internals.md, models.md, quants.md, performance.md, package.md |
| `build/` | Outputs: `splash`, `splash.metallib`, `host-step.metallib`, engine objects, `libsplash.a` |
| `python/`, `.venv/` | Vendored/built CPython for packaging |

**Languages**: C++20 (runtime), Obj-C++ (`*.mm`: Metal backend, ANE, bootstrap), Metal 4
shaders, Python 3.12–3.14 (server/installer/dev), Swift (app).

**Build**: root `Makefile` → `all` (build/splash), `install MODEL=…`, plus `dev/Makefile`:
`check`, `test-engine{-cpu,-metal}`, `test-python`, `test-http-real`, `package`, `app`,
`dmg`, `release-app`. Flags `-std=c++20 -O3 -Wall -Wextra -Werror`, Metal `-std=metal4.0
-O3`, `MACOS_MIN_VERSION=26.4`. `dev/tools/package_app.py` bundles engine + metallib +
CPython + Python server into `Splash.app`.

## Process architecture

```
Splash.app (Swift)
  └─ spawns: splash serve --model X --port N --offline   (Python server process)
       └─ spawns: splash serve-native MODEL_DIR …        (C++ engine subprocess)
            stdin/stdout binary pipes, protocol "SPLH" v16
```

- App drives everything: kill/restart server per model switch (`--registered-models`),
  poll `/status` every 2 s, parse console logs into UI events.
- Python server is authoritative HTTP surface; engine is authoritative for capacity/context
  (refuses unservable `--max-context`).
- Binary protocol (`server/protocol.py` ↔ `runtime/engine/Protocol.*`): magic `SPLH`,
  header `<4sHHQ>` (16 B), frames: Request/Cancel/Stop/MaskResponse (client→engine);
  READY, START, TOKENS, MASK_REQUEST, DONE, ERROR, STATUS_JSON, PROMPT_PROGRESS,
  WARMING (engine→client). Grammar masks computed in Python, delivered per request.
- Crash supervision: restart policy with backoff; 2 consecutive failures → in-flight
  requests quarantined 1 h; gives up → exit 69; `serve_record` tells the app why
  (PORT/CONFIGURATION/MODEL/INTERNAL/STOPPED + loading/warming/recovering/recovered/ready/failed).

## Server (Python) — HTTP API

| Method | Path | Purpose |
|---|---|---|
| GET | `/`, `/chat-assets/*` | built-in chat web UI (`--no-webui` disables) |
| GET | `/health`, `/ready` | liveness / readiness |
| GET | `/status` | full snapshot (capabilities, caches, latency, lanes…) |
| GET | `/metrics` | Prometheus text |
| GET | `/v1/models`, `/v1/models/{name}` | model list (registered models marked `"served": false`) |
| POST | `/v1/chat/completions` (+ `/count_tokens`) | OpenAI Chat, SSE streaming |
| POST | `/v1/completions` | text completion |
| POST | `/v1/responses` (+ GET/DELETE `/v1/responses/{id}`) | OpenAI Responses, stored |
| POST | `/v1/messages` (+ `/count_tokens`) | Anthropic Messages dialect |
| POST | `/tokenize`, `/apply-template` | tokenizer/template utilities |
| POST | `/v1/judgments`, `/v1/systemone` | logit scoring (no generation) |
| POST | `/v1/memory/release` | free engine weights while idle (409 if busy) |

- One process = one model (positional `MODEL_DIRECTORY`); switching = app restarts server.
  Request naming a registered-not-served model → 503 `model_not_served`, `Retry-After: 5`.
- Validation: strict body checks (413/415/400), `null` = omitted, auth bearer
  (`--api-key`/env), Host/Origin allowlists, queue `--queue-size` (503 over).
- Streaming: SSE `data: {json}\n\n`, keepalive comment every ≥2 s of silence, disconnect
  polling cancels the engine job; `stream_options.include_usage`; `return_progress`
  emits prefill progress.
- Frontend: chat-template quoting (client text cannot emit template tags), reasoning
  effort precedence, tools/JSON schema validation, images (≤64) + PDF worker, sampling
  merges family defaults + `--sampling-default`.
- Engine call: `subprocess.Popen(splash serve-native …)`, strict stream checking
  (`ProtocolFatal` on violation), one reader thread + CPU finalizer thread.

## Engine (C++/Metal)

- **Loading** (`runtime/model/`): GGUF find (single or `-0000K-of-0000N` split), plan
  images per family (`HybridGguf` qwen35/35moe, `Qwen4ExpGguf` hyper-connections + QSA
  indexer + PLE n-gram, `FlintGguf` all-attention with sliding windows/sinks); per-layer
  images (`layer-N.bin`, `head.bin`, `embedding.bin`, `ple.bin` streamable). Full
  MLX/safetensors path too (MXFP8 lossless).
- **Execution** (`runtime/ops/`): plans per row class; tile selection by GPU family:
  Apple9 register tile, Apple7/8 simdgroup MMA tiles (this M1/M2 port; upstream needs ≥9),
  Apple10/11+ MPP (`MetalPerformancePrimitives` tensor ops, macOS 26.2+). Prefill runs
  2048-token chunks with int8-activation tiles; decode ≤64 rows (lanes = concurrent
  requests); scheduler interleaves decode gap target + contended prefill floor.
- **KV/memory**: paged KV (32 tokens/page), disk tier, spill reads, persistent prefix
  cache (`--cached-states exact`), MemoryGovernor streams MoE experts from SSD
  (`--expert-memory`).
- **Kernel families**: staged quant GEMM (shared/), GDN recurrent scan (decode+prefill),
  paged/sparse/QSA attention, MoE routing (256/512 expert slots), DFlash speculative
  draft (7-token proposals, tree verify ≤16 rows), sampling (1024 threads × 8 groups),
  ANE FFN prefill handoff, host-step metallib.
- **Key constants** (`runtime/metal/abi/`): context max 1,048,576 (YaRN over native
  262,144), lanes max 8 (default 4), KV block 32, tile geometry per kernel family
  (see `Gguf.h`: `GGUF_TILE_COLUMNS 64`, staged 128 rows/32 cols/step 32, prefill
  128 rows × 128 threads, register tile 16 cols/128 threads, sampling shards 16…).

## Known constraints / weaknesses (replica opportunities)

1. **One model per server process** — switching kills/restarts; a replica could manage
   the engine in-process or hot-swap.
2. **MPP kernels need macOS 26.2+ and this fork is the M1/M2 path** — tile code must
   compile per OS; the int8 prefill tile needed a rewrite for 26.x destination-only
   cooperative tensors.
3. **No load/unload HTTP API** — model lifecycle is app-out-of-band.
4. App polls `/status` (2 s) instead of push events; a replica could stream status.
5. Python server + vendored CPython in the bundle = large app; a replica could use Swift
   natively end-to-end.
6. Request quarantine/crash recovery is sophisticated — worth keeping as-is conceptually.
