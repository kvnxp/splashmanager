# Task: llama.cpp engine metrics

## Goal
Show llama.cpp serving metrics in the dashboard. llama-server runs with
`--metrics` and serves a Prometheus text exposition at `/metrics` on the same
port the app already knows, so no extra port or scrape target is needed: the
app polls that endpoint, parses the text format, and maps the relevant
`llamacpp:*` series (verified against llama-b12902) into a typed struct the
frontend renders in dedicated dashboard sections.

## Subtasks
- [x] 1. Prometheus parser + typed fetch (Go)
      New `app/splash/engine_metrics.go`: `parseProm()` text parser
      (comments skipped, labeled series collapse to bare name, NaN/Inf
      skipped) and `llamaMetricsFrom()` mapping the known series into a
      `LlamaMetrics` struct (prompt/predicted token totals + seconds,
      decode steps, tokens max, requests processing/deferred, busy slots,
      spec decode draft/accepted, engine RSS via `ps` of the persisted
      `engine_pid`). Add `SplashClient.doRaw()` for the text endpoint.
      Unit tests with a realistic exposition sample.
- [x] 2. API binding + generated types
      Expose `API.LlamaMetrics()` through mygo, regenerate `app/src/mygo.ts`
      so the frontend gets the typed `LlamaMetrics`.
- [x] 3. Dashboard llama.cpp sections (TS)
      `app/src/views/dashboard.ts`: replace the llama.cpp placeholder with
      sections — Performance (avg decode tok/s = predicted tokens /
      predicted seconds, avg prefill tok/s, live decode tok/s from the
      per-poll delta), Requests (processing, deferred, busy slots), Prompt
      cache (cached token share), Totals (decode steps, tokens max, spec
      decode acceptance), Memory (engine RSS). Poll `API.llamaMetrics()`
      on the same mounted-view interval mlx-serve uses.
- [x] 4. Verify + docs
      `go build ./... && go vet ./... && go test ./... -timeout 180s`,
      `npx tsc --noEmit`, `bun run build:web`; update `docs/architecture.md`
      and `docs/structure.md` rows; move this file to `docs/task/complete/`.
