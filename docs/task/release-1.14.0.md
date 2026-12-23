# Task: Release 1.14.0

## Goal
Ship everything merged on `dev` since v1.13.0 as v1.14.0:
the ANE calibration status/button in Settings → Engine and the
Dashboard density rework (auto-fit cards, two-column panels).

## Subtasks
- [x] 1. Prepare on dev: bump + notes draft
      Bump the app version to 1.14.0 in `app/mygo.config.ts`
      (single source; the workflow also injects it from the
      tag), commit on `dev`.
- [ ] 2. Merge, notes, tag, push
      Merge `dev` into `main`, add curated
      `docs/release-notes/1.14.0.md` on `main` (ANE calibration
      button, Dashboard density), tag `v1.14.0` from that
      commit, push `main` and the tag; wait for the Release run
      to succeed (re-tag onto a new commit if GitHub cancels it
      while queued, as with 1.13.0).
- [ ] 3. Verify the published release
      The GitHub Release for v1.14.0 is public (not draft) with
      the DMG, app zip and SHA256SUMS and the curated notes;
      downloaded assets match SHA256SUMS and the app bundle
      reports 1.14.0.
- [ ] 4. Close out
      Check subtasks here on `dev`, move this file to
      `docs/task/complete/`, commit and push `dev`.
