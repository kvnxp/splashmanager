# Task: Harden the release workflow and deploy v1.10.0

## Goal
The v1.7.0 deploy ran but published nothing: the single `release` job was cancelled by GitHub after 15 min with **zero steps executed** (wedged `macos-15` runner; logs lost with it). Analysis of all six release runs shows the build+publish work is ~90 s (build 57 s, publish 10 s) — the elapsed time is runner queueing, which exploded across runs (queue wait 4 s → 304 s → 604 s). Publish is the last step and no intermediate artifacts are kept, so any runner loss before it means no release. Harden the workflow (explicit job timeout so a wedged runner fails visibly, one build retry, build artifacts uploaded as backup right after checksums), then deploy v1.10.0 (dev placeholder already `1.10.0`): merge `dev` → `main`, tag `v1.10.0`, and verify the run publishes the release with DMG, ZIP and SHA256SUMS. The `macos-15` pin stays (deliberate, see workflow comment).

## Subtasks
- [x] 1. Harden `.github/workflows/release.yml`
      `timeout-minutes: 45` on the job; build step retries once on failure; new "Upload build artifacts (backup)" step (`actions/upload-artifact@v4`, 7-day retention) after Checksums. Validate YAML parses.
- [x] 2. Merge and tag
      Commit on `dev`, push; merge `dev` → `main` (`--no-ff`), push `main`; tag `v1.10.0` and push the tag.
- [x] 3. Monitor the release run
      Poll the GitHub API (no `gh` CLI in this environment) until the `v1.10.0` run concludes; if cancelled again, report queue/step evidence — the uploaded artifacts (subtask 1) are the fallback.
- [x] 4. Verify the published release
      `GET /repos/kvnxp/splashmanager/releases/tags/v1.10.0` shows the release with `splashmanager-1.10.0-arm64.dmg`, `-arm64.zip` and `SHA256SUMS` attached.
