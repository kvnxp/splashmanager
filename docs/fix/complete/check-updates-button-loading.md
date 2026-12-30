# Fix: Check for updates button shows no loading state

## Goal
Pressing "Check for updates" (Models header) gave no feedback while
the provider queries ran (up to ~15s per model): the button stayed
enabled with its idle label, inviting duplicate clicks. The button
now disables itself and reads "Checking for updates…" until the
check settles, following the recheck-button pattern in
`settings.ts` (disabled in the handler, restored in `finally`).

## Subtasks
- [x] 1. Loading state on the Check for updates button
      `app/src/views/models.ts`: capture the button element; on click
      set `disabled` + "Checking for updates…" label, restore both in
      `finally` (success re-renders the view anyway).
- [x] 2. Verify and ship
      `npm run typecheck`, `npm run build:web`; commit and push `dev`
      (version stays 1.34.0, already bumped this cycle and unreleased).
