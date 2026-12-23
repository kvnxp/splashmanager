# Task: Agent-owned deploy version bumps (tenths for small changes, integer for large ones)

## Goal
The agent owns deploy versioning from now on. Record the bump rule so future pushes follow it without asking: small changes and fixes bump the tenths digit (minor in `X.Y.Z`, patch resets), and large changes bump the integer (major, minor and patch reset). Apply the rule to the already-pushed notification-cards change (a small change on top of the released `0.1.1`).

## Subtasks
- [x] 1. Record the bump rule
      Add the rule to the Versioning section of `docs/release.md` and a Deploy / Version Bumps section in `AGENTS.md`: agent bumps the placeholder on pushes to `dev`; small/fixes → tenths (`0.1.1` → `0.2.0`), large → integer (`0.2.0` → `1.0.0`).
- [x] 2. Bump the placeholder for the notification-cards change
      `app/mygo.config.ts` `version: "0.1.1"` → `"0.2.0"` and the matching mention in `README.md`.
- [x] 3. Verify and close the task
      Confirm no stale placeholder references remain outside historical docs, typecheck the web app, move this file to `docs/task/complete/`, then commit and push to `dev`.
