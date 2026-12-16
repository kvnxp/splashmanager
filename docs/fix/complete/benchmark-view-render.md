# Fix: Benchmark view never re-rendered the prompt list

## Goal
The Benchmark view built its DOM once at construction while the prompt
list loads asynchronously (`API.listBenchmarks`), so the list always
showed "No prompts yet." and neither added prompts nor test summaries
appeared. Add a `render()` that refills the summary and prompt-list
containers whenever the state changes (load, add prompt, run test).

## Subtasks
- [x] 1. `app/src/views/benchmark.ts`: introduce `summaryBox`/`promptBox`
      containers and a `render()` that refills them from state; call it
      after `load()`, after adding a prompt and after each test run.
- [x] 2. Verify: `bun run typecheck`, `bun run build:web`, rebuild the
      app bundle and restart it; the three default benchmarks now show.
- [x] 3. Move this file to `docs/fix/complete/`.
