# Fix: App updates section in Settings → General

## Goal
Extend the app self-update (completed task `app-self-update`) with user controls in **Settings → General**: an **App updates** card with two persisted toggles — automatic update checks and update notifications — plus a **Recheck for updates** button that reports the result in place and surfaces the notifications card on demand. The confirmation modal (which warns the app will close and reopen updated) stays as is. Settings persist as launch options (`app_update_checks`, `app_update_notifications`, default on = anything but `"off"`).

## Subtasks
- [x] 1. Settings → General: App updates card (`app/src/views/settings.ts`)
      In `generalSection()`, after the launch-option cards: a card titled "App updates" with switch toggles for automatic checks and notifications (immediate save, `class:"switch"` styled-checkbox pattern like the existing toggles), registered in `readControls` so the section Save (replace-all semantics) preserves them, a current-version line (`API.appVersion()`), and a **Recheck for updates** button that calls `API.appUpdateInfo()`, writes the outcome into the row description (up to date / update available / check failed), and dispatches `splash:recheck-app-update` when a newer version exists.
- [x] 2. Gate the automatic checks (`app/src/app.ts`)
      `checkAppUpdate(force = false)` reads the two launch options: automatic cadence checks are skipped when `app_update_checks` is `"off"`; card display is skipped when `app_update_notifications` is `"off"` (caught-up clearing still runs). `splash:recheck-app-update` runs `checkAppUpdate(true)`, bypassing both gates but still respecting a persisted Dismiss. `splash:app-update-settings-changed` (dispatched by the toggles) hides a showing card when notifications were just turned off, otherwise re-runs the non-force check.
- [x] 3. Bump the version
      Placeholder `1.0.0` → `1.1.0` (small change, tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 4. Verify and close the fix
      Typecheck + web build, bundle sanity check for the new UI strings, move this file to `docs/fix/complete/`, then commit and push to `dev`.
