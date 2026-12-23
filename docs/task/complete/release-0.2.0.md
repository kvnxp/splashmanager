# Task: Release 0.2.0

## Goal
Deploy SplashManager 0.2.0 following `docs/release.md`: merge `dev` into `main`, add curated release notes, tag `v0.2.0`, and verify the Release workflow publishes the DMG. This is a tenths bump (small change: colored engine update cards, one per engine) on top of the released `0.1.1`.

## Subtasks
- [x] 1. Merge `dev` → `main`
      Confirm CI is green on `dev`, merge `origin/dev` into `main` locally (direct merge, no PR), and push `main`.
- [x] 2. Add release notes on `main`
      Create `docs/release-notes/0.2.0.md` summarizing the notification-cards change since `0.1.1`, commit on `main`, and push.
- [x] 3. Tag `v0.2.0` and verify the Release workflow
      Tag the `main` HEAD `v0.2.0`, push the tag, watch the Release workflow to success, and confirm the GitHub Release has the DMG + `SHA256SUMS` with the curated notes.
- [x] 4. Close out
      Check off this list, move this file to `docs/task/complete/` on `main`, merge `main` back into `dev` to resync (release notes and closure), and push both branches.
