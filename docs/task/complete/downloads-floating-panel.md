# Task: Downloads button + floating panel in the titlebar

## Goal
The downloads list only exists inside the Download view. Add a download icon button in the titlebar, next to the engine-updates bell, that opens a floating panel with the downloads list from anywhere in the app. The panel is non-modal (no backdrop, the app stays usable), shows the most recent download first, and updates live from the existing global downloads poll. The Download view keeps its current list (same rendering, same newest-first order).

## Subtasks
- [x] 1. Reuse the jobs list from the floating panel
      In `app/src/views/downloads.ts`: export `jobsSection` with an optional title, sort jobs newest-first by `created_at`, and export `sampleJobSpeeds(samples, jobs)` (parameterized version of the poll sampling) so the panel can show live speed/ETA with its own samples map.
- [x] 2. Add the titlebar button and floating panel (`app/src/app.ts`)
      Always-visible download icon button (existing `downloads` sidebar icon) left of the bell, with an active-count badge fed by `pollDownloads`. Panel: fixed top-right below the titlebar, `min(430px, 94vw)`, scrollable, no backdrop; toggles from the button, closes via its × button or Esc (focus returns to the button, `aria-expanded` kept in sync); empty state "No downloads yet". Re-render on each poll while open.
- [x] 3. Bump the version
      Placeholder `0.3.0` → `0.4.0` (small change, tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 4. Verify and close the task
      Typecheck + web build, confirm the panel code is in the bundle, move this file to `docs/task/complete/`, then commit and push to `dev`.
