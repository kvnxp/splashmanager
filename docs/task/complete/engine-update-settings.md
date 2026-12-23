# Task: Engine update checks + recheck in Settings → Engine

## Goal
Mirror the App updates controls (Settings → General) for engines: each engine card in **Settings → Engine** (Splash, MLX-serve, llama.cpp) gains an "Automatic checks" toggle (frontend notification-check cadence per engine), an "Update notifications" toggle (card/bell display per engine), and a **Recheck for updates** button that reports the outcome in place and surfaces the notifications card on demand. Toggles persist as launch options (`engine_update_checks_<kind>` / `engine_update_notifications_<kind>`, default on). The existing Splash backend "Auto-update" toggle (Go startup log check, setting `engine_autoupdate`) is a separate mechanism and stays untouched. Small change → placeholder `1.1.0` → `1.2.0`.

## Subtasks
- [x] 1. Per-engine controls helper (`app/src/views/settings.ts`)
      `engineUpdateControls(kind, withHeader)` inside `engineSection()`: two default-on `switch` toggles saved immediately to launch options (dispatching `splash:engine-update-settings-changed` with the kind), plus a Recheck row whose button fetches latest/installed for the kind, writes the result into its description (up to date / newer available / source unreachable), and dispatches `splash:recheck-engine-update` when a newer version exists. Spread into all three cards: Splash (no extra header, both render branches, after the existing Auto-update row), MLX-serve and llama.cpp (with an UPDATES header).
- [x] 2. Gate the frontend engine checks (`app/src/app.ts`)
      Extract `checkEngineKind(kind, force)` from `checkEngineUpdates`: automatic runs skip a kind whose `engine_update_checks_<kind>` is `"off"` and skip showing its card when `engine_update_notifications_<kind>` is `"off"` (without marking it shown). `splash:recheck-engine-update` runs the forced variant (bypasses both gates and the shown guard, still respects persisted Dismiss). `splash:engine-update-settings-changed` hides that kind's showing card when notifications were turned off (clearing the shown guard so re-enabling reshows), otherwise re-runs its automatic check.
- [x] 3. Bump the version
      Placeholder `1.1.0` → `1.2.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 4. Verify and close the task
      Typecheck + web build, bundle sanity check for the new UI strings/events, move this file to `docs/task/complete/`, then commit and push to `dev`.
