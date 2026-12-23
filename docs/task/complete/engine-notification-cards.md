# Task: Engine notification cards — per-engine color and one card per engine

## Goal
Engine update notification cards (floating panel in `app/src/app.ts`) are hard to tell apart and can pile up: each new upstream release of the same engine adds another card, even when an older pending card for that engine is still shown. Give each engine its own accent color (left border + title, with the engine name kept as text so color is never the only signal) and keep at most one pending card per engine — the most recently detected release replaces any older pending card for that engine. The bell badge count then equals the number of engines with pending updates (max 3).

## Subtasks
- [x] 1. Add per-engine color tokens
      Define `--engine-splash`, `--engine-mlx-serve`, and `--engine-llama-cpp` in `:root` in `app/src/style.css`, each a `light-dark()` pair meeting ≥4.5:1 text contrast and ≥3:1 non-text contrast on the card background in both schemes (Splash teal `#0f766e`/`#59e6e0`, MLX-serve violet `#7c3aed`/`#c084fc`, llama.cpp amber `#b45309`/`#ff9f0a`).
- [x] 2. Deduplicate pending cards to one per engine (most recent wins)
      In `app/src/app.ts`, key `pendingByKey` by engine kind instead of `kind:latest`. In `checkEngineUpdates`, a newly detected release for an engine replaces the older pending entry for that engine (delete + set so it renders at the bottom as newest); already-shown/dismissed `kind:latest` keys still suppress re-adding that exact version, and a dismissed version is still superseded by a newer release. If the installed version catches up to the latest (`current === latest`), drop any stale pending card for that engine. Keep the bell badge count driven by `pendingByKey.size`.
- [x] 3. Color each notification card by engine
      In `renderUpdateList`, set `data-engine` on the card and use `var(--engine-<kind>)` for the card's left accent border and its title color. The engine label text stays unchanged so the card is identifiable without color.
- [x] 4. Verify and close the task
      Typecheck/build the web app (and run tests if available), then move this file to `docs/task/complete/`.
