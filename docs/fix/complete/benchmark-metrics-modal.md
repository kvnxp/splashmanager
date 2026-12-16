# Fix: Benchmark "Iniciar test" shows no metrics

## Goal
Clicking "Iniciar test" ran the two benchmark phases silently; the user
only saw the summary card update. Open a metrics modal when a test starts,
showing the dashboard-style cards: prefill t/s, decode t/s, context,
generated tokens, total time and model.

## Subtasks
- [x] 1. `app/src/views/benchmark.ts`: extend `TestSummary` with
      `generatedTokens`; add `tokS()` and `metricCard()` helpers.
- [x] 2. Add `openResultModal()` (modal-wide, metric-grid): placeholder
      while running, then the metric cards on success or the error
      message on failure; wire it into `runTest`.
- [x] 3. Verify: `bun run typecheck`, `bun run build:web`, rebuild the
      app bundle, restart it and confirm the served bundle serves the
      new modal code.
- [x] 4. Move this file to `docs/fix/complete/`.