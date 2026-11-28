# Task: Clarify the two ports in Settings (Network shows the API URLs)

## Goal
Remove the confusion between the **engine port** (local only, 8000, `splash_base`) and the **app API port** (the router, 8080, `api_port`). Network must show where clients connect to the API (derived URLs, read-only); the engine URL keeps living in Engine as its only editor.

## Subtasks
- [x] 1. Network section: replace "Splash URL" (splash_base editor) with read-only API URLs derived from `api_port` + listeners (`http://127.0.0.1:<port>`, `http://<ip>:<port>`); keep Add/Remove interface.
      File: `app/src/views/settings.ts` `networkSection()`. Remove the `splashBase` input, Test and Save rows.
- [x] 2. Engine section: the Port row becomes the only `splash_base` editor — description clarifies it is local-only (127.0.0.1, relay destination) and gains a Test button (`pingSplash` on the current base).
      File: `app/src/views/settings.ts` `engineSection()` port row.
- [x] 3. API section: cross-reference — port row notes that network access is added via Network.
      File: `app/src/views/settings.ts` `apiSection()`.
- [x] 4. Verify: `bun run typecheck` clean, `bun run build` produces the app.
