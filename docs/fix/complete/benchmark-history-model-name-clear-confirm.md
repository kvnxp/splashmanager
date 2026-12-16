# Fix: History shows registry model name and clear confirmation

## Goal
History items show the model's registry name (e.g. `unsloth/<repo>`) instead
of the engine namespace (`local/<id>`), and Clear history asks for
confirmation before deleting.

## Subtasks
- [x] 1. Store the registry model id (`app/src/views/benchmark.ts`)
      The history entry keeps the selected registry id (repo-style name from
      the model registry) instead of the engine-served id returned in
      `BenchmarkResult.model`.
- [x] 2. Clear history confirmation dialog
      [Clear history] opens a confirmation modal (count of stored tests,
      Cancel / Clear history buttons, same pattern as the model delete
      confirmation); deletion runs only after confirming.
- [x] 3. Verify
      `bun run typecheck`, `bun run build:web`, `bun run build`.