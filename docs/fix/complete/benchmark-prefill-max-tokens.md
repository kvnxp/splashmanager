# Fix: Benchmark prefill fails with "max_tokens must be a positive integer"

## Goal
The Benchmark "Run test" prefill phase sent `max_tokens: 0` to
`/v1/chat/completions`. The engine's output-budget validation
(`_output_budget`, engine `server/frontend.py`) rejects any budget that is
not a positive integer, so every prefill test failed with
`HTTP 400 {"error":{"message":"max_tokens must be a positive integer",…}}`
and no metrics were produced. Send the minimum positive budget (1 token)
for prefill instead — the single generated token is noise next to the
prompt, and the prefill measurement stays meaningful.

## Subtasks
- [x] 1. `app/splash/benchmark.go`: prefill payload sends `max_tokens: 1`
      (was 0); update the `runBenchmarkTask` doc comment to state that the
      engine requires a positive budget and 1 token is the minimum.
- [x] 2. `app/src/views/benchmark.ts` + `app/splash/benchmark_test.go`:
      update the comments describing the prefill wire request, and make the
      fake engine / recorded-request assertions expect `max_tokens: 1` for
      the prefill phase.
- [x] 3. Verify: `go test ./splash/…`, `bun run typecheck`,
      `bun run build:web`; rebuild the app bundle so the running app picks
      the fix up on restart.
- [x] 4. Move this file to `docs/fix/complete/`.