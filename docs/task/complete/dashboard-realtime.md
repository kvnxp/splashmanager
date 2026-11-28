# Task: realtime dashboard from engine /status

## Goal
The Dashboard must show the engine's live stats from `GET /status`
(schema v8), refreshed every poll tick (2 s). Today the Go `Status`
struct predates the real schema: `latency.http_ttft` is declared a
distribution but is a histogram (the "HTTP TTFT" card shows "—"), and
the interesting live numbers (TTFT/ITL, prefill tok/s, queue, KV cache,
memory headroom, uptime) are not captured at all.

## Subtasks
- [x] 1. Align the Status struct with the real /status schema (v8)
      `app/splash/status.go`: add `ready`, `memory_pressure`,
      `admission.waiting`, `kv` (pages allocated/active, bytes),
      `loop.tick_host_ms`, `cache` (hit_rate, reused_tokens),
      `metrics.ttft_ms` / `itl_ms` (distributions),
      `metrics.prefill_tokens_per_second`,
      `metrics.draft_acceptance_rate`,
      `memory_governor` charged/headroom, `scheduler`
      queued/prefilling/decoding, `instance` model/started_at,
      `transport.pending`. Make `latency.*` a histogram
      (buckets/count/sum). Verified by decoding the user's real
      /status payload (kept out of the repo, test fixture in /tmp).
- [x] 2. Dashboard cards with the live values
      `app/src/views/dashboard.ts`: Decode tok/s (+draft acceptance),
      Prefill tok/s, TTFT p50/p95 (metrics.ttft_ms), ITL p50/p95,
      Active requests (+phases), Queue (scheduler queued + admission
      waiting), Memory (current/peak + headroom), KV cache
      (pages active/allocated + hit rate + reused tokens), Context,
      Uptime (instance.started_at), Health (ready + memory pressure +
      thermal), Weights, SSD. All driven by the 2 s poll (already
      flowing through SplashState.status).

## Verification
- `go test ./...` including a decode test of the real schema payload.
- E2E mock serving /status: dashboard cards render live values.
