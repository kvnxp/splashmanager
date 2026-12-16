# Fix: "Start test" runs immediately with no model choice

## Goal
Clicking "Start test" ran the benchmark right away against whichever
model happened to be served. Open a modal instead: a model select at the
top (preselected with the loaded model), the metrics area below, and a
[Cancel] [Start test] footer. The test starts only on "Start test"; if
the selected model is not the served one it is loaded on demand first.

## Subtasks
- [x] 1. `app/src/views/benchmark.ts`: replace the immediate `runTest` +
      `openResultModal` with `openTestModal(prompt)` — model select filled
      from `API.knownModels()` (preselected with `state.model`), metric
      grid with "—" placeholders, prompt preview, and a `modal-foot` with
      [Cancel] [Start test].
- [x] 2. `run()`: load the selected model on demand via `API.autoLoad`
      polling (up to 10 min) when it differs from the served model, then
      run prefill + decode and fill the metric cards; errors surface in
      the metrics area.
- [x] 3. Verify: `bun run typecheck`, `bun run build:web`, rebuild the
      app bundle, restart it, and confirm the served bundle carries the
      new modal code.
- [x] 4. Move this file to `docs/fix/complete/`.