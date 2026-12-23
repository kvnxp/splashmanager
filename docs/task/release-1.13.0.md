# Task: Deploy v1.13.0

## Goal
Publish SplashManager 1.13.0 following `docs/release.md`: confirm
`dev` is green, merge `dev` into `main`, add curated release notes
for 1.13.0 on `main`, tag `v1.13.0`, and verify the Release workflow
publishes the DMG, app zip, and `SHA256SUMS`. This is the next
release on top of `v1.12.0`; the only functional change since then
is the chip-based Splash engine source (official `incoai/splash`
on M3+, `paperniuk/splash` port on M1/M2) with the manual source
override in Settings → Engine. The local-dev placeholder is
already `1.13.0`.

## Subtasks
- [x] 1. Confirm dev is green and the release scope is correct
      Check the latest `dev` CI conclusion for `2f6a5f9`; confirm the
      diff since `v1.12.0` is only the splash chip-source selection
      (backend + Settings UI + tests + docs), with
      `app/mygo.config.ts` and `README.md` at `1.13.0`.
- [ ] 2. Merge dev into main and add release notes
      Merge `dev` → `main` with `--no-ff`, push `main`, then create
      and commit `docs/release-notes/1.13.0.md` on `main` describing
      the per-chip Splash engine source and the Settings override.
- [ ] 3. Tag and push v1.13.0
      Create annotated tag `v1.13.0` on the `main` release commit and
      push the tag so the Release workflow starts.
- [ ] 4. Monitor the workflow and verify the published release
      Poll the Release run until it concludes (if the macos-15
      runner wedges in queue again, re-push the tag to re-trigger);
      verify the GitHub Release for `v1.13.0` is published with the
      curated notes and has `splashmanager-1.13.0-arm64.dmg`,
      `splashmanager-1.13.0-arm64.zip`, and `SHA256SUMS` attached.
