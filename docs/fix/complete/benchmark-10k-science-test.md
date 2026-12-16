# Fix: 10k-token prefill benchmark with science question

## Goal
Add a second benchmark test next to the unified 5k one: a ~10,000-token
prompt (random run id, repeated passage) that ends in a science question the
model answers — one streaming request measuring the same metrics (prefill via
TTFT, decode speed) over a much larger prefill context.

## Subtasks
- [x] 1. Backend: prompt variant (`app/splash/benchmark.go`)
      Add `Variant` to `BenchmarkRequest` ("" / "5k" → the existing essay
      prompt; "10k" → ~10k-token passage + science question). `benchmarkPrompt`
      takes the variant and scales the passage repetitions (205 → ~5k tokens,
      415 → ~10k tokens measured on the live engine).
- [x] 2. Backend tests (`app/splash/benchmark_test.go`)
      Assert the 10k variant generates a longer prompt containing the science
      question and still records timings/speeds; keep the existing unified
      tests passing with the new signature.
- [x] 3. View (`app/src/views/benchmark.ts`)
      Second test card ("10k prefill · science question") with its own Start
      button; the run-test modal takes the variant, sends it in the request
      and labels the summary/history accordingly.
- [x] 4. Regenerate bindings and verify
      `bun run generate`, `go test ./splash/ ./apiserver/`, `bun run typecheck`,
      `bun run build:web`, `bun run build`.
- [x] 5. Run the 10k test against the live engine and record the result
      Equivalent streaming request against http://127.0.0.1:8009 (served
      Qwen4 model): report prompt tokens, TTFT/prefill tok/s, decode tok/s.

      Result (local/Qwen4-35B-A3B-MLX-4bit, 10,020 prompt tokens, 256
      generated): TTFT 10,952 ms → prefill 914.9 tok/s; decode 77.4 tok/s
      (3,296 ms); total 14,248 ms. The run completed the full 256-token
      generation answering the science question.

## Notes
- 415 passage repetitions measured 10,020 tokens on the live engine (the 5k
  variant's 205 reps measured 4,976).
- The running app must be restarted to pick up the rebuilt bundle.