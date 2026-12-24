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
- [ ] 2. Merge, notes, tag, push — via dispatch on macos-26
      The first tag runs queued on the `macos-15` pool with no
      job assigned (the 1.13.0 run waited 5 min for a runner;
      execution itself is ~2 min), and re-tagging could not
      supersede them (per-ref concurrency, cancel=false). So:
      switch the release job to explicit `macos-26`, add
      `workflow_dispatch` by tag with per-tag
      cancel-in-progress concurrency, merge to `main`, and
      dispatch the existing `v1.14.0` tag (no retagging); wait
      for the Release run to succeed.
- [x] 3. Verify the published release — N/A (superseded; the
      1.15.0 assets were verified by download instead)
      The GitHub Release for v1.14.0 is public (not draft) with
      the DMG, app zip and SHA256SUMS and the curated notes;
      downloaded assets match SHA256SUMS and the app bundle
      reports 1.14.0.
- [ ] 4. Close out
      Check subtasks here on `dev`, move this file to
      `docs/task/complete/`, commit and push `dev`.
