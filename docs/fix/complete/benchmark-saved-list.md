# Fix: Benchmark saved list with results and detail modal

## Goal
Redesign the Benchmark view per the follow-up request: a single list
of prompts (addable via a form that shows phase-specific inputs: prefill
has only a prompt; decode has prompt + max new tokens + temperature),
the saved prompt definitions persisted in the backend, above the list a
summary of the last test (última prueba realizada, model, context,
prefill, decode, all time) and a history of past test runs (opened by
the "Historial" button). Each prompt row ends with an "Iniciar test"
button; clicking it runs the prompt as a prefill (max_tokens 0) then a
decode (max_tokens 64, temperature 0.7) and records the test summary
and history.

## Subtasks
- [x] 1. Backend: add `ID` to `BenchmarkRequest`/`BenchmarkResult`; add
      `ListBenchmarks`/`SaveBenchmarks` API methods that persist the
      saved definitions in the store (settings key), so the frontend can
      load/save the list.
- [x] 2. Regenerate the mygo TypeScript bindings (ID fields, new
      `listBenchmarks`/`saveBenchmarks` bindings).
- [x] 3. Benchmark view: single prompt list; "Add prompt" modal (phase
      select; prefill: prompt only; decode: prompt + max new tokens +
      temperature); "Iniciar test" per row runs prefill then decode
      (max_tokens 0 / max_tokens 64, temp 0.7) via two sequential
      `API.benchmark` calls; summary of the last test and history modal
      (past runs with prompt, model, context, prefill, decode, all time).
- [x] 4. Verify: `bun run typecheck` in `app/`, `go test ./...` in
      `app/`, and `bun run build:web` (web assets rebuilt).
- [x] 5. Move this file to `docs/fix/complete/`.
