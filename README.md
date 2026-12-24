# SplashManager

A macOS desktop manager for local LLM inference engines — Splash,
MLX-serve and llama.cpp — with model downloads, per-model launch
options, generation profiles and an OpenAI/Anthropic-compatible API
relay with an embedded web UI.

SplashManager does not ship an inference engine of its own: it
downloads, installs and supervises public engine builds (Splash from
[paperniuk/splash](https://github.com/paperniuk/splash), MLX-serve from
[ddalcu/mlx-serve](https://github.com/ddalcu/mlx-serve), llama.cpp
from [ggml-org/llama.cpp](https://github.com/ggml-org/llama.cpp)),
then serves models through them behind one stable API port.

## Features

- **Three engines, one manager.** Splash serves MLX and GGUF; MLX-serve
  serves MLX and GGUF (via its embedded llama.cpp backend); llama.cpp
  serves GGUF. Loads resolve through an auto chain (preferred engine
  first, then fallbacks in canonical order), skipping engines that are
  not installed. GGUF models default to llama.cpp; Splash and
  MLX-serve can be pinned per model.
- **Engine management (Settings → Engine).** Install the latest engine
  from its release source or browse a local release archive; switch
  between installed versions, remove old ones, and see each version's
  size and install date. Live download/install progress (percent
  while downloading, indeterminate while extracting) shows on the
  engine cards. When a newer engine version is available, a floating
  notification card offers **View changelog** (opens the engine's
  GitHub release page) and **Install now** — the pending offer stays
  up after reading the notes.
- **Model downloads.** Search Hugging Face and ModelScope, with a
  background download manager: HTTP Range resume from `.part` files,
  SHA-256 verification against published checksums, disk-space
  preflight, retry/cancel, and per-file progress with speed and ETA.
  Quant groups, split GGUF shards and aux files (mmproj, imatrix,
  drafts) are preselected sensibly. Model updates can be checked
  against the Hub (`POST` revisions by sha/lastModified).
- **Per-model launch options** (model modal, auto-saved):
  engine choice (Auto/pin), context, KV/state precision, memory
  budgets, prefill bounds, draft models (DFlash2/DSpark) and vision
  projectors, llama.cpp levers (GGUF LoRA adapters `--lora`/
  `--lora-scaled`, control vectors, override-tensor, reasoning
  budget, PLE/Engram table), and a dedicated **ANE tab** for Splash
  (Neural Engine prefill: `--disable-ane`, `--ane-ffn-share`,
  `--ane-ffn-minimum-rows`, `--recalibrate-ane`) and MLX-serve ANE
  flags. Unknown keys are refused by the launcher rather than
  silently passed.
- **Standalone API router.** A detached daemon owns the public API
  port (default `127.0.0.1:8080`) and survives app quit while an
  engine is active, so clients (coding agents, scripts) keep a stable
  OpenAI Chat Completions / Responses and Anthropic Messages surface.
  The app window (and the embedded web relay on `:8090`) serves the
  same UI in a browser via a `POST /rpc` bridge + SSE events.
  Optional Bearer auth; per-model generation profiles are injected
  into requests that omit the fields.
- **Dashboard & sessions.** Live status, decode/prefill rates, TTFT,
  cache hit rate, memory and model info unified across engines;
  llama.cpp slot sessions can be saved/restored (slot KV persisted
  per model), and prompts stream live from the engine logs.
- **Profiles, benchmarks, logs.** Named generation presets assigned
  per model or as default; in-process benchmark runs; a unified log
  view (`app`/`engine`/`api` sources) with copy support.

### Word of caution on the engines

Splash's Neural Engine prefill splits dense-model FFNs between GPU
and the ANE (calibrated on first start, ~1.5x faster long-prompt
prefill on M1 Max for the dense Qwen3.8-27B). If you attach a LoRA
adapter that changes dense FFN projections, that split is disabled
for the model (full FFN on GPU). Splash LoRA/loop-adapter flags are
**not** wired in SplashManager yet (only llama.cpp LoRA is); see
[engine launch notes](docs/architecture.md).

## Install

### From a release (recommended)

1. Download the latest DMG from
   [Releases](https://github.com/kvnxp/splashmanager/releases/latest)
   (`splashmanager-<version>-arm64.dmg`) and verify it against the
   published `SHA256SUMS`.
2. Open the DMG and drag `SplashManager.app` to `/Applications`.
3. The app is **ad-hoc signed** (not notarized): on first launch,
   right-click → Open, or System Settings → Privacy & Security →
   Open Anyway.

Requires macOS 12 or later on Apple Silicon (the DMG is arm64-only).

### First run

- On first run with no engine configured, the app installs the latest
  Splash engine automatically (official `incoai/splash` on M3 or
  newer Macs, the `paperniuk/splash` M1/M2 port on older chips);
  MLX-serve
  and llama.cpp engines install from **Settings → Engine** when you
  need them (each engine has its own install/version panel).
- Models live in `~/splashmanager/models` by default; downloads also
  land in the HF cache at `~/splashmanager/hf-cache`
  (`HF_HUB_CACHE` is set for engine launches). Folders are
  configurable in **Models → ⚙**.

## Usage

1. **Add models** — Models view: browse the local folders, or open
   **Downloads**, search Hugging Face/ModelScope, pick a model folder
   and quant, and download.
2. **Load a model** — click Load on a model row (or “Change…”/“Load
   with…” to pin an engine). The load walks the engine chain;
   progress streams to the Logs view and the dashboard reflects the
   live engine state.
3. **Call the API** — point your client at
   `http://127.0.0.1:8080` (OpenAI Chat Completions, OpenAI Responses,
   Anthropic Messages, streaming, tool calls, images/PDFs). Set the
   API key in **Settings → API** to require Bearer auth, or add LAN
   IPs there to accept connections from other interfaces. The web UI
   is the same app at the relay port (`:8090`) in a browser.
4. **Tune it** — per-model options in the model modal (engine, ANE,
   precision, memory, drafts, llama.cpp extras); engine-wide defaults
   in **Settings → Engine**; generation presets in **Profiles**.

## Development

Prerequisites: macOS (Apple Silicon), Go 1.27.x, Bun, Node ≥ 22.

```sh
git clone https://github.com/kvnxp/splashmanager.git
cd splashmanager
git checkout dev          # development happens on dev; main is the release branch
cd app
bun install --frozen-lockfile
bun run dev               # builds bin/splashrouter, then `mygo dev` (Vite on a dynamic port)
```

Useful commands (in `app/`):

| Command | What it does |
|---|---|
| `bun run dev` | Splashrouter sidecar + `mygo dev` window with the Vite dev server |
| `bun run build` | `mygo build`: runs `build:web`, compiles, emits `build/darwin-arm64/` (`.app` + `.dmg`) |
| `bun run build:web` | `tsc` + Vite + esbuild shim → stages the UI into `apiserver/ui/` for the `go:embed` |
| `bun run typecheck` | `tsc --noEmit` |
| `bun run generate` | Regenerates `src/mygo.ts` bindings from the Go API (committed; do not hand-edit) |
| `go vet ./...` / `CGO_ENABLED=0 go test ./...` | Go checks (pure Go; no cgo) |

Notes:

- The app is a Go + TypeScript (Vite) app via
  [mygo](https://www.npmjs.com/package/mygo-cli): `mygo.config.ts`
  defines the bundle (`com.kvnxp.splashmanager`), `version: "1.23.0"`
  is the local-dev version placeholder (releases inject the tag
  version), and `buildCommand`/`devCommand` hard-code `bun`.
- `start.sh` at the repo root is a gitignored local launcher (not
  tracked — recreate it if you need it).
- CI (`.github/workflows/ci.yml`) runs vet/test/typecheck on Linux
  for pushes/PRs to `dev` and `main`.

## Releases

Releases are built by GitHub Actions from a version tag on `main`:

```
dev ──merge──▶ main ──tag vX.Y.Z──▶ Release (.dmg + SHA256SUMS + notes)
```

- Develop on `dev`; merge to `main` to land code (publishes nothing
  by itself).
- Write `docs/release-notes/<version>.md` on `main`, then tag
  `v<version>` and push the tag — the **Release** workflow builds on
  `macos-15`, injects the version, and publishes the DMG with the
  curated notes (fallback: GitHub auto-generated notes).
- Public repo ⇒ GitHub-hosted standard runners (incl. macOS arm64)
  are free/unlimited. The app stays ad-hoc signed for now
  (notarization is a deferred decision).

Full runbook: [docs/release.md](docs/release.md).

## Project layout

| Path | What |
|---|---|
| `app/` | The app: Go backend (`main.go`, `splash/`, `store/`, `apiserver/`, `routerd/`, `cmd/splashrouter/`) + TypeScript frontend (`src/views/`, `src/components/`) |
| `app/src/mygo.ts` | Generated Go↔TS bindings (`bun run generate`; do not edit by hand) |
| `app/apiserver/ui/` | Built web UI staged by `build:web` (gitignored output; `.keep` placeholder) |
| `docs/` | Project documentation (below) |
| `engine/` | Reference engine material (installer script + a vendored mlx-serve binary tree); the app downloads real engines at runtime |
| `.github/workflows/` | `ci.yml` (checks) and `release.yml` (tag-triggered DMG releases) |

State lives in `~/splashmanager/` (`splashmanager.db`, `engines/`,
`models/`, `hf-cache/`, `router.json`, logs). Details:
[docs/architecture.md](docs/architecture.md).

## Documentation

- [docs/architecture.md](docs/architecture.md) — app architecture,
  module map, ports, engine chain, storage layout.
- [docs/release.md](docs/release.md) — how releases are cut.
- [docs/api.md](docs/api.md), [docs/server.md](docs/server.md),
  [docs/models.md](docs/models.md), [docs/internals.md](docs/internals.md),
  [docs/quants.md](docs/quants.md), [docs/performance.md](docs/performance.md),
  [docs/mlx-serve.md](docs/mlx-serve.md), [docs/model-parameters.md](docs/model-parameters.md),
  [docs/validate.md](docs/validate.md) — **upstream Splash engine**
  documentation vendored in this repo (the engine SplashManager
  supervises): API fields, server flags, model formats, internals,
  quant guidance. Note `docs/package.md` describes the upstream
  engine's own packaging (Sparkle/notarization), not this app.
- [docs/ui/](docs/ui/) — upstream app UI/design notes.

## Status

Stable for personal use; actively developed on `dev`. There is no
`LICENSE` file yet — treat the code as all-rights-reserved until one
is added (the bundled engine binaries keep their own licenses).

## Credits

- [paperniuk/splash](https://github.com/paperniuk/splash) — the
  unofficial M1/M2 port of Inco's Splash (installed on M1/M2 Macs).
- [incoai/splash](https://github.com/incoai/splash) — upstream Splash
  (installed on M3 and newer Macs).
- [ddalcu/mlx-serve](https://github.com/ddalcu/mlx-serve) and
  [ggml-org/llama.cpp](https://github.com/ggml-org/llama.cpp) — the
  other managed engines.
- Built with [mygo](https://www.npmjs.com/package/mygo-cli) (Go +
  TypeScript desktop apps).
