# Task: Benchmark defaults — three seed benchmarks

## Goal
The Benchmark view starts empty ("No prompts yet."). Ship three default
benchmarks so the view is useful out of the box, while keeping the
"Add prompt" flow for user-defined ones:

1. **Prefill speed** — a long prompt, phase `prefill` (measures prompt
   processing tok/s).
2. **Decode speed** — a short prompt, phase `decode`, 64 tokens (measures
   generation tok/s).
3. **Long context** — a long prompt ending in a question, phase `decode`
   (generation under load).

## Subtasks
- [x] 1. Register the Main Task
      Create this file at `docs/task/benchmark-defaults.md`.
- [x] 2. Seed the defaults in the backend (Go)
      Add `defaultBenchmarks()` to `app/splash/benchmark.go` and make
      `ListBenchmarks` return them when nothing has been saved yet (a
      saved list — including a user's additions — always wins; the
      defaults carry stable ids so a first save persists them as-is).
- [x] 3. Test the seeding
      Extend `app/splash/benchmark_test.go`: an empty store lists the
      three defaults with the right phases/ids; a saved list is returned
      unchanged (no seeding on top).
- [x] 4. UI: readable rows for long prompts
      `app/src/views/benchmark.ts`: rows show a phase label plus a
      truncated prompt preview (the default prefill/long-context prompts
      are long), and the summary/history lines truncate too.
- [x] 5. Verify
      `go build ./... && go vet ./... && go test ./...` in `app/` and
      `npx tsc --noEmit`; then move this file to `docs/task/complete/`.