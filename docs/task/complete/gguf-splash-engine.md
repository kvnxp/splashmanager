# Task: GGUF with Splash engine, llama.cpp first by default

## Goal
Paperniuk's splash (M1/M2 port of Inco's Splash, and upstream Splash on
M3+) serves GGUF files directly: `splash serve --model org/repo:QUANT`
selects the GGUF target from the Hub, and locally
`splash serve --model local/<id> --model-dir <path>` prepares a GGUF file,
a split GGUF, or a directory holding GGUF targets of one name
(`docs/models.md` "Local model files"; `install/local.py`
`prepare_local_model`). The app's local launch already goes through that
path (`buildServeArgs` passes `--model local/<id> --model-dir <path>`),
so a GGUF model row can run on Splash with no new serving code — but the
app currently blocks it in three places: the engine wizard excludes
`splash` for GGUF models, an unpinned GGUF load always starts with
mlx-serve, and the model modal's effective-engine display follows that
default.

Change the GGUF default order so **llama.cpp is first** (the user keeps
llama.cpp as the priority engine for GGUF), with the other installed
engines behind it in the existing auto-chain fallback:

- Unpinned GGUF load: llama.cpp first, then the rest in canonical order
  (`EngineChain` from llama-cpp: llama-cpp → splash → mlx-serve).
- Pinned GGUF load: the pinned engine runs alone (unchanged rule) —
  pinning `splash` must now be possible from both selectors.
- The engine wizard (`Load with…` / `Change…` in the model modal) lists
  Splash for GGUF models as well.
- `ModelEngines` (list badges) and the modal's `effEngine` resolve an
  unpinned GGUF to llama.cpp, matching the load.
- Vision on Splash+GGUF: the local launcher does **not** auto-detect an
  `mmproj-*.gguf` beside the weights — `install/local.py` `_inspect`
  builds the repo from the target files only, so images need an explicit
  `--mmproj <file>` (a GGUF target without one serves text only).
  Add a per-model `splash_mmproj` override (path to the projector GGUF)
  that `buildServeArgs` passes as `--mmproj` when set and on disk, so
  vision GGUFs keep working on Splash. Without the override the model
  serves text-only on Splash (the upstream behavior) — no auto-detection
  is claimed, and the modal's Vision field is llama.cpp-only already.
- Draft on Splash+GGUF: the shared `draft_path` override already feeds
  `--draft-model` when it exists and is not DSpark (`buildServeArgs`);
  Splash takes the family's released DFlash2 draft from the HF cache
  when unset. No change needed; DSpark drafts stay llama.cpp-only.

## Subtasks
- [x] 1. Backend default order for GGUF
      `app/splash/process.go` `loadLocked`: an unpinned GGUF load starts
      with llama.cpp instead of mlx-serve (pinned loads unchanged; the
      pinned-not-installed fallback to the default engine still applies
      and now resolves a GGUF to llama.cpp). `app/splash/client.go`
      `ModelEngines`: same resolution so list badges match. Update the
      stale comments (`process.go`, `client.go`) and the generated
      binding comment in `app/src/mygo.ts` (`modelEngines`).
- [x] 2. Splash launch passes `--mmproj` for GGUF vision
      `app/splash/process.go` `buildServeArgs`: when the per-model
      `splash_mmproj` override (or a `splash_mmproj` launch option) names
      a file on disk, append `--mmproj <path>` (requires `--model-dir`,
      which every Splash launch already passes; never combined with
      `--language-only` — the app passes neither flag, so no conflict).
      A stale path is skipped, like `draft_path`. Add the override key
      to `app/store/store.go` next to the other override constants.
- [x] 3. UI: Splash selectable for GGUF
      `app/src/views/models.ts`: `engineWizard` kinds for GGUF become
      `["llama-cpp", "splash", "mlx-serve"]` (llama.cpp first, matching
      the default order); the modal description under Engine updates
      ("Splash serves MLX and GGUF, …"); `effEngine` resolves an
      unpinned GGUF to `llama-cpp`; the Advanced "Vision projector"
      field gains the Splash note (auto-detection is llama.cpp-only;
      Splash needs `splash_mmproj`). The Splash-only field visibility
      (`!mlx && !lcpp`) already shows for `splash`, so the precision
      tabs light up for a GGUF pinned to Splash with no further change.
- [x] 4. Tests + verification
      Update `TestGGUFDefaultsToMLXServe` (now llama.cpp first, chain
      keeps splash → mlx-serve behind it; give the test an installed
      llama.cpp fake) and `TestModelEngines` (gguf-model → llama-cpp).
      Add a `buildServeArgs` test: `--mmproj` rides when `splash_mmproj`
      exists on disk and is omitted when missing. Run `go test ./...`,
      `npm run typecheck`, `npm run build:web`.
- [x] 5. Docs + completion
      Update the two GGUF-default sentences in `docs/architecture.md`
      (`engine_launch.go` / `process.go` rows). Move this file to
      `docs/task/complete/` when all subtasks pass.
