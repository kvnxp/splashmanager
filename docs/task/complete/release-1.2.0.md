# Task: Release 1.2.0

## Goal
Deploy SplashManager 1.2.0 following `docs/release.md`: merge `dev` into `main`, add curated release notes, tag `v1.2.0`, and verify the Release workflow publishes the DMG + app zip + `SHA256SUMS`. This is a major bump (integer rule) on top of the released `0.2.0`: downloads panel with pause/resume, app self-update from GitHub releases, and update toggles + recheck for the app and every engine.

## Subtasks
- [x] 1. Merge `dev` → `main`
      Confirm CI is green on `dev` (go vet, typecheck; one pre-existing local-only `TestCacheStatsAndClear` failure from the developer's real cache dir, passes with a clean HOME and in CI), merge `origin/dev` into `main` locally (direct merge, no PR), and push `main`.
- [x] 2. Add release notes on `main`
      Create `docs/release-notes/1.2.0.md` summarizing the downloads panel, self-update, and update settings since `0.2.0`, commit on `main`, and push.
- [x] 3. Tag `v1.2.0` and verify the Release workflow
      Tag the `main` HEAD `v1.2.0`, push the tag, and watch the Release workflow to success (run 51384085338; the first launch's attempts were cancelled in queue, relaunched by recreating the tag). Confirm the GitHub Release has the DMG + zip + `SHA256SUMS`, the zip's SHA-256 matches `SHA256SUMS`, the extracted bundle reports version 1.2.0, and the DMG mounts with the app inside.
- [x] 4. Close out
      Check off this list, move this file to `docs/task/complete/` on `main`, merge `main` back into `dev` to resync (release notes and closure), and push both branches.
