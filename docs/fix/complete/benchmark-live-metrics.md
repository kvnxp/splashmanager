# Fix: benchmark modal metrics are static (not live like the dashboard)

## Goal
The run-test modal only showed "—" placeholders and filled the metric
cards after the test finished. Make the metrics live like the dashboard:
while the test runs, poll the engine snapshot and render dashboard-style
live rows (phase badge, progress bar, tok/s, token counts) for the model
load and the active request; pin the final metric cards on completion.

## Subtasks
- [x] 1. `app/src/views/benchmark.ts`: inside `openTestModal`'s `run()`,
      add a 500 ms timer that redraws live rows from `state.loadProgress`
      (loading stage) and `state.status.active_requests` (prefill/decode
      stages) using the dashboard's `requestRate` delta sampler,
      `progress`/`progress-bar` bars (real % when the total is known,
      indeterminate otherwise) and `live-row`/`live-stats` layout; clear
      the timer in `finally`.
- [x] 2. Verify: `bun run typecheck`, `bun run build:web`, `bun run
      build`, restart the app.
- [x] 3. Move this file to `docs/fix/complete/`.