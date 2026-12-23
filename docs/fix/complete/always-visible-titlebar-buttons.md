# Fix: Downloads and notifications buttons always visible in the titlebar

## Goal
Both titlebar buttons must always be visible. The downloads button already is; the engine-updates bell currently hides itself when there are no pending updates. Keep the bell permanently visible instead: dimmed with no badge at zero pending, full opacity with the count badge when updates are pending, and inert to clicks at zero (the updates panel is already empty/hidden then, so toggling would only flip invisible state).

## Subtasks
- [x] 1. Keep the bell always visible (`app/src/app.ts`)
      Remove the `display:none` handling from `updateBell` creation and `renderUpdateBadge`: at zero pending show it dimmed (`opacity:.45`, no badge, title/aria "No engine updates pending" / "Engine updates (none pending)"); at pending > 0 show full opacity with the count badge as today. Clicking at zero pending does not dispatch the toggle event.
- [x] 2. Bump the version
      Placeholder `0.4.0` → `0.5.0` (small fix, tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 3. Verify and close the fix
      Typecheck + web build; move this file to `docs/fix/complete/`, then commit and push to `dev`.
