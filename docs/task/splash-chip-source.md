# Task: Install the Splash engine from the right source per chip (M3+ → incoai)

## Goal
Today the app always downloads the Splash engine from
`paperniuk/splash` — the unofficial M1/M2 port (`1.9.1-m1` style
versions). That fork's own README says: "On an M3 or newer, use
official Splash… Nothing here is faster there", and upstream
`incoai/splash` refuses GPUs older than the M3 family. So the
engine source must follow the chip:

- **M1/M2** → `paperniuk/splash` (`splash-<v>-m1-arm64-macos26.tar.gz`)
- **M3 and newer** → `incoai/splash` (`splash-<v>-arm64-macos26.tar.gz`, no `-m1` suffix)

Verified against incoai's 1.9.1 release (2026-12-21): the tarball
layout is identical to paperniuk's (top dir `splash-<v>-arm64-macos26/`
holding `engine/splash`, `install/launcher.py`, `python/bin/python3`)
and the `.sha256` sidecar format matches, so this is a drop-in
source swap in the existing install pipeline — only the repo base
and the version-string shape differ. Update detection already
works across the switch: the app compares installed vs latest
versions as strings, so an M3 Mac holding `1.9.1-m1` is offered
`1.9.1` (and later incoai releases) as an update.

## Subtasks
- [ ] 1. Chip-based source selection in `app/splash/engines.go`
      Detect the chip generation from `sysctl -n
      machdep.cpu.brand_string` (parse `Apple M(\d+)`; overridable
      var for tests, same pattern as the existing URL stubs).
      M3+ selects incoai (`releases/latest` API + download base),
      everything else (M1/M2, unknown) selects paperniuk. Wire the
      selector into `latestEngineVersionURL` and the splash branch
      of the web-install download URL. Keep the per-repo URL vars
      test-stubbable; update `engines_test.go` stubs to the new var
      names and add tests: brand-string parsing (M1/M2/M3/M4/Intel/
      empty) and incoai latest+install selection under a stubbed
      M3 brand string.
- [ ] 2. UI and docs wording
      Settings → Engine "Latest version" row must stop hardcoding
      `(paperniuk/splash)` (two rows in `app/src/views/settings.ts`).
      Update `README.md` (engine source lines) and
      `docs/architecture.md` (`engines.go` row) to describe the
      chip-based source, and add an M3+ pointer to the header of
      `engine/install-m1-smart.sh`. The Splash changelog link in
      `app/src/engine-changelog.ts` intentionally stays on
      paperniuk: the fork publishes notes for the same versions.
- [ ] 3. Bump the dev placeholder 1.12.0 → 1.13.0 (tenths rule)
      Focused backend change on top of the 1.12.0 dev state:
      `app/mygo.config.ts` `version:` and the mirrored value in
      `README.md`.
- [ ] 4. Verify and push
      `CGO_ENABLED=0 go test ./...` + `go vet ./...` in `app/`,
      `bun run typecheck`, `bun run build:web`; commit and push
      `dev`; confirm CI green on the new head.
