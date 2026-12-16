# Fix: Benchmark history persisted in the database

## Goal
Store benchmark test results in the app database (SQLite settings table) so
the history survives restarts, and add a Clear history action.

## Subtasks
- [x] 1. Backend history store (`app/splash/benchmark.go`)
      `BenchmarkHistoryEntry` (label, model, token counts, TTFT, prefill/decode
      speeds, decode/total ms, `at` epoch ms) persisted as a JSON list under
      the `benchmark_history` settings key, newest first, capped at 200
      entries. New API methods: `AppendBenchmarkHistory` (At zero → now),
      `ListBenchmarkHistory`, `ClearBenchmarkHistory`.
- [x] 2. Go tests (`app/splash/benchmark_history_test.go`)
      `TestBenchmarkHistory` (round-trip, newest-first order, At default,
      field fidelity, clear) and `TestBenchmarkHistoryCap` (250 appends keep
      the newest 200).
- [x] 3. UI (`app/src/views/benchmark.ts`)
      History loads from the database on view start (newest entry fills the
      "Last test run" card); each finished test is appended to the store and
      the local list; the history modal gained a [Clear history] button that
      wipes the store and re-renders the empty list.
- [x] 4. Verify
      Bindings regenerated (`bun run generate`), `go test ./splash/ ./apiserver/`
      ok, `gofmt` clean on touched files, `bun run typecheck`, `build:web`,
      `build` ok.