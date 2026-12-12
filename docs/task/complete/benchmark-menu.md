# Task: Benchmark menu option with prefill/decoder tests

## Goal
Move the dashboard's "Test prompt" button out of the Dashboard header and
into a new "Benchmark" menu option. Inside Benchmark there are prefill and
decoder tests: each test is customizable (prompt, decode token cap,
temperature), the tests can be run together (one action, in parallel), and
the results show per-test output plus token metrics (prompt tokens for the
prefill test, generated tokens and tok/s for the decoder test).

## Subtasks
- [x] 1. Register the Main Task
      Create this file at `docs/task/benchmark-menu.md` with the goal and
      this subtask list.
- [x] 2. Add the backend Benchmark API (Go)
      Add `app/splash/benchmark.go`: `BenchmarkRequest` (phase "prefill"
      or "decode", prompt, max_tokens for decode, temperature for decode)
      and `BenchmarkResult` (phase, model, prompt tokens, generated
      tokens, tok/s, wall ms, text, error). Add `func (a API) Benchmark(
      []BenchmarkRequest) ([]BenchmarkResult, error)` that resolves the
      served model, runs the requested tests (prefill sends
      `max_tokens: 0`, decode sends the configured `max_tokens` and
      `temperature`), parses the OpenAI reply/usage, and returns one
      result per request in order. Add `app/splash/benchmark_test.go`
      with a fake engine server (httptest) covering a prefill and a
      decode run, default prompt, and the no-model error.
- [x] 3. Regenerate the mygo TypeScript bindings
      Run `bun run generate` in `app/` so `src/mygo.ts` picks up the
      new `API.Benchmark` binding and the new types.
- [x] 4. Move the button to the menu and create the Benchmark view
      In `app/src/app.ts` add a "Benchmark" menu item (Server group)
      and import the new view. In `app/src/views/dashboard.ts` remove
      the "Test prompt" header button and the `testPromptModal`
      function (the capability moves to Benchmark).
- [x] 5. Build the Benchmark view
      Create `app/src/views/benchmark.ts`: a prompt input (shared),
      a prefill test (prompt only, no decode budget) and a decoder
      test (max new tokens, temperature), run/prefill, run/decoder
      and run/all buttons (run all sends both tests together via the
      new API in one call), and a results area listing each test's
      phase, prompt tokens, generated tokens, tok/s, wall ms and text
      (decode only). Show per-test state (running/done/error).
- [x] 6. Verify
      `bun run typecheck` in `app/` passes, `go test ./...` in `app/`
      passes, and the web assets under `app/apiserver/ui/assets` are
      rebuilt if the toolchain allows.
- [ ] 7. Move this task file to `docs/task/complete/`
