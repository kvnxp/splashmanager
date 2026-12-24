# Task: Release 1.15.0

## Goal
Publish SplashManager 1.15.0 (thinking badge on Dashboard live
request rows + the unpublished 1.14.0 contents: ANE calibration
button/status and denser Dashboard). Supersedes v1.14.0, whose
Release run on macos-26 was cancelled after 15 min with zero
steps executed and never published.

## Subtasks
- [x] 1. Merge dev into main and push
      Merge commit on main, docs/release-notes/1.15.0.md
      committed, CI on the main push green before tagging.
- [x] 2. Tag v1.15.0 and publish
      Annotated tag on the merge commit pushed to origin; the
      Release workflow (macos-26) builds the .dmg/.zip assets
      and SHA256SUMS.
- [x] 3. Verify the published release
      Release page shows 1.15.0 with assets; downloaded assets
      match SHA256SUMS.
- [x] 4. Close out
      Mark release-1.14.0 superseded, complete both task files
      on dev.

Done: merged to main (7da1cd4 + bf3e252), tagged v1.15.0.
The hosted macOS runners never picked up the Release job
(queued on macos-26, then macos-15, zero steps), so it was
built locally on an arm64 Mac and published via the GitHub
API; assets verified by download + SHA256SUMS. See the
manual fallback in docs/release.md.
