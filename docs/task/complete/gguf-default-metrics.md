# Task: GGUF default engine + mlx-serve metrics on the dashboard

## Goal
Two engine-agnostic gaps: (1) GGUF models should default to mlx-serve — its
`--engine auto` routes .gguf to the embedded llama.cpp/ds4 engines — unless
the model's own config pins an engine; (2) the dashboard only understands
Splash's /status schema, so with mlx-serve it renders empty — the engine's
`/metrics.json` (always on via --metrics) is the data source there.

## Use cases
- GGUF model + no per-model engine override → loads on mlx-serve (auto
  chain still applies: mlx-serve → splash if the load fails).
- GGUF model + pinned engine in the model modal → pinned engine alone.
- MLX (safetensors) model → the general Default engine decides, per-model
  pin overrides (unchanged).
- Dashboard while the managed engine is mlx-serve → mlx-serve metrics
  (tokens/throughput, requests, GPU/memory, prefix-cache hit rate) polled
  from /metrics.json; Splash keeps its /status panels.

## Subtasks
- [x] 1. Backend: GGUF defaults to mlx-serve in `LoadModel` (only when the
      per-model override is unset; auto chain still applies)
      (`app/splash/process.go` + test).
- [x] 2. Backend: `EngineMetrics` struct + `API.EngineMetrics()` fetching
      the engine's `/metrics.json` (mlx-serve only), `API.ProcessEngineKind()`
      exposing the running attempt's kind (`app/splash/client.go`).
- [x] 3. Frontend: `engineKind` in the poll state; the dashboard renders an
      mlx-serve metrics view from `/metrics.json` (performance, requests,
      memory, prefix cache) when the engine kind is mlx-serve
      (`app/src/state.ts`, `app/src/views/dashboard.ts`).
- [x] 4. mygo bindings regeneration; tests (gguf default, metrics parse);
      verify (build, tests, tsc) + docs rows + task file →
      `docs/task/complete/`.
