# Task: Engine install date + install progress in Settings

## Goal

Two engine-management improvements in Settings → Engine:

1. Each installed engine version shows **when it was installed**, so the
   user can tell how old a build is (e.g. when deciding whether an
   update notice is worth acting on, or which leftover version to
   remove).
2. While an engine is downloading/installing, the Settings page shows
   the live **download + install progress** for every engine card — not
   just Splash. Today the llama.cpp card shows only a status badge with
   no progress bar (its busy re-render loop exists but never reads the
   progress), and the Splash/MLX cards show a bar labelled
   "Downloading…" even during the extracting phase.

Backend prerequisites already exist: per-kind install status
(`API.engineInstallStatusFor`) and percent progress
(`API.engineInstallProgressFor`) are live for all three kinds; the
gap is a recorded install timestamp and uniform progress rendering.

## Subtasks

- [x] 1. Record and expose the engine install date
      `app/splash/engines.go`: add `InstalledAt int64` (unix seconds,
      JSON `installed_at`) to `InstalledEngine`. Record it in the store
      meta KV (`engine_installed_at:<kind>:<version>`, mirroring the
      established `engine_release_error:<kind>` pattern) at the two
      successful install completions — `InstallEngineFromArchiveFor`
      and `installWebFor` after `installArchiveIn` returns — alongside
      archiving installs done by the shell script (which bypass the
      app entirely). `InstalledEnginesFor` populates the field:
      recorded value if present, else the installed dir's `ModTime`
      (Go extracts discard tar times, so dir mtime ≈ install time;
      shell-script installs preserving build times remain approximate
      but are the best available signal). Tolerate a nil store
      (fallback 0/dir mtime) rather than failing the listing. Clear
      the key on `RemoveEngineVersion` (there is no DeleteSetting;
      `SetSetting(key, "")`). Regenerate bindings with
      `bun run generate` and confirm the `mygo.ts` diff is confined to
      the `InstalledEngine` interface.
- [x] 2. Show the install date on each installed-engine row (Settings)
      `app/src/views/settings.ts`: in the three installed-version
      lists (Splash `enginesCardRows`, MLX-serve card, llama.cpp card),
      append a short relative/absolute date to each row's description
      line (e.g. `· installed Dec 21, 2026` from `e.installed_at`,
      omitted when 0). Keep the existing size/path text intact; the
      custom llama.cpp runners already carry `created_at` and may show
      it the same way if it falls out naturally, but that is not a
      requirement.
- [x] 3. Show download/install progress uniformly on all engine cards
      `app/src/views/settings.ts`:
      - llama.cpp card (`renderLcpp`): read
        `API.engineInstallProgressFor("llama-cpp")` while busy and
        render the same progress row the Splash/MLX cards have (bar +
        `Downloading… N%` text) inside its Install status row, keeping
        the existing 1.5s busy re-render.
        - Splash and MLX-serve cards: label the progress by phase —
        `Downloading… N%` while the status is `downloading`, and an
        installing/extracting label (indeterminate) while `installing`
        — instead of always saying "Downloading…". Extract each card's
        duplicated progress-row markup into one shared helper
        (`installProgressRow(status, progress)`) used by all three
        cards, preserving each card's existing Cancel-button placement.
      Also make sure the buttons that start an install kick off the
      busy-poll re-render for their card (llama.cpp install button
      currently relies on the self-rescheduling render loop only).
- [x] 4. Verify build, typecheck and tests
      `go vet ./...` + `go test ./...` (add assertions: install records
      a timestamp and `InstalledEnginesFor` exposes it; a legacy dir
      without a record falls back to dir mtime), `bun run typecheck`,
      Vite production build. Manually confirm the generated
      `mygo.ts` diff stays within the `InstalledEngine` interface.
