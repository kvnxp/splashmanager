# Fix: Unified 5k-token streaming benchmark

## Goal
Replace the phase-based benchmark tests (separate prefill/decode prompts with a
saved prompt list) with a single unified test, per the user's reference script:
one streaming `/v1/chat/completions` request over a generated ~5,000-token
prompt (a random run id defeats any prefix cache), `max_tokens` 256,
`temperature` 0.7, `stream_options.include_usage`. The test reports the
prefill speed (prompt tokens / TTFT) and the decode speed
((generated − 1) / decode time) from a single run.

## Subtasks
- [x] 1. Replace the benchmark backend (`app/splash/benchmark.go`)
      Drop `Phase`, the seed benchmarks and the saved-list store
      (`defaultBenchmarks`, `ListBenchmarks`, `SaveBenchmarks`). `Benchmark`
      runs each request sequentially: an empty prompt generates the unified
      ~5k-token prompt (random id + repeated passage + essay question), the
      request streams with defaults `max_tokens` 256 / `temperature` 0.7, and
      the SSE body is parsed to record TTFT (first content delta), decode time
      (first token → stream end), token counts (usage with chunk-count
      fallback) and the generated text. Add a streaming POST helper to
      `app/splash/client.go`. Result fields: `ttft_ms`, `prefill_tok_s`,
      `decode_tok_s`, `decode_ms`, `total_ms`, `prompt_tokens`,
      `generated_tokens`, `model`, `text`, `err`.
- [x] 2. Update the backend tests (`app/splash/benchmark_test.go`)
      Fake engine answers with an SSE stream (delta chunks + usage chunk +
      `[DONE]`); assert the unified request shape (stream, usage request,
      defaults 256/0.7), the generated prompt (contains the random run id),
      and the timing/rate fields. Remove the saved-list tests.
- [x] 3. Rewrite the Benchmark view (`app/src/views/benchmark.ts`)
      Single unified test: the view shows the test description plus a Start
      button; the run-test modal keeps the model select, on-demand load and
      live engine rows, then fills metric cards: Prefill (tok/s), Decode
      (tok/s), TTFT, Context, Generated, All time, Model. Remove the saved
      prompt list and Add-prompt modal; keep the last-test card and History.
- [x] 4. Regenerate bindings and verify
      `bun run generate` (mygo), `go test ./splash/ ./apiserver/`,
      `bun run typecheck`, `bun run build:web`, `bun run build`.
- [x] 5. Run the test against the live engine and record the result
      Execute the equivalent streaming request against the running engine
      (http://127.0.0.1:8009, served Qwen4 model) and report the measured
      TTFT/prefill tok/s and decode tok/s.

      Result (local/Qwen4-35B-A3B-MLX-4bit, 4,976 prompt tokens, 256
      generated): TTFT 5,177 ms → prefill 961.2 tok/s; decode 64.3 tok/s
      (3,965 ms); total 9,141 ms.

## Notes
- The generated prompt repeats one English sentence 205 times (≈ 4,976
  tokens on the live engine) — tuned after a first 150-rep run measured
  only 3,656 tokens.
- The running app must be restarted to pick up the rebuilt bundle.