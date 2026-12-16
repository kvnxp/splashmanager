# Fix: Benchmark history detail view

## Goal
Make the Benchmark test history a wide modal where every item is clickable
and opens a detail view with the full metrics of that test run (speeds,
timings, token counts, model, timestamp).

## Subtasks
- [x] 1. History items carry a timestamp (`app/src/views/benchmark.ts`)
      Add `at` (epoch ms) to `TestSummary`, set it when a test finishes, and
      show the run time on each history item.
- [x] 2. Wide history modal with clickable items
      The History modal uses the `wide` sheet; each item is a clickable card
      (label · time · context/generated · speeds) that opens the detail
      modal.
- [x] 3. Test detail modal
      Clicking an item opens a wide modal titled "Test details" with the
      metric grid: Prefill (tok/s), Decode (tok/s), TTFT, Context, Generated,
      Decode time, All time, Model, plus the variant label and timestamp.
- [x] 4. Verify
      `bun run typecheck`, `bun run build:web`, `bun run build`.