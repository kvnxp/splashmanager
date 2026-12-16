# Fix: History items show model name and duration

## Goal
Each benchmark history item starts with the model the test ran on and shows
how long the test took.

## Subtasks
- [x] 1. History item text (`app/src/views/benchmark.ts`)
      Item title becomes `<model> — <label> — <clock time>`; the subtitle ends
      with `took <seconds> s` (total time in seconds) instead of the raw
      "all time … ms".
- [x] 2. Verify
      `bun run typecheck`, `bun run build:web`, `bun run build`.