# Task: Deploy v1.12.0

## Goal
Publish SplashManager 1.12.0 following `docs/release.md`: confirm
`dev` is green, merge `dev` into `main`, add curated release notes
for 1.12.0 on `main`, tag `v1.12.0`, and verify the Release workflow
publishes the DMG, app zip, and `SHA256SUMS`. This is the next
release on top of `v1.10.0`; the local-dev placeholder is already
`1.12.0` after the small unload fix (`1.11.0`) and the downloads
panel overhaul (`1.12.0`) on `dev`.

## Subtasks
- [x] 1. Confirm dev is green and the release scope is correct
      Check the latest `dev` CI conclusion for `f3a9c66`; confirm the
      diff since `v1.10.0` is only the mlx-serve unload fix and the
      downloads panel UI/engine-install unification, with
      `app/mygo.config.ts` and `README.md` at `1.12.0`.
- [ ] 2. Merge dev into main and add release notes
      Merge `dev` → `main` with `--no-ff`, push `main`, then create
      and commit `docs/release-notes/1.12.0.md` on `main` describing
      the unload fix and the unified, readable downloads panel.
- [ ] 3. Tag and push v1.12.0
      Create annotated tag `v1.12.0` on the `main` release commit and
      push the tag so the Release workflow starts.
- [ ] 4. Monitor the workflow and verify the published release
      Poll the Release run until it concludes; verify the GitHub
      Release for `v1.12.0` is published with the curated notes and
      has `splashmanager-1.12.0-arm64.dmg`,
      `splashmanager-1.12.0-arm64.zip`, and `SHA256SUMS` attached.
