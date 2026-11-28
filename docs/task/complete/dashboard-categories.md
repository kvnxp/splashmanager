# Task: dashboard organized by categories

## Goal
Show the recommended extra /status values (current batches,
decode-gap causes, KV active bytes + window, memory accounts,
quantization, device, window context, modalities) and reorganize the
Dashboard into elegant per-category sections instead of one flat grid.

## Subtasks
- [x] 1. Struct: capture the new fields
      `app/splash/status.go`: `metrics.current_decode_batch` /
      `current_prefill_batch` (width, wall_ms, tok/s, tokens),
      `metrics.decode_gap_causes` (named fields — the payload's
      `prefill_ms` key is a bare number, so a map would break the
      whole decode), `metrics.drafted/accepted_draft_tokens`,
      `model_timing` last wall ms, `kv.active_bytes` + `kv.window`
      (full/slim pages, slim bytes), `memory_plan.device` (name,
      cores, RAM), `memory_plan.model` (window context),
      `memory_plan.budget.context_bounds`, `identity` dtype/kv
      format, `input_modalities`, `http` connections/requests.
      Fixture + test updated with real values.
- [x] 2. Sections UI
      `app/src/views/dashboard.ts`: banner on top, then sections —
      Performance (decode/prefill tok/s, current batch, TTFT, ITL +
      gap, gap causes, loop tick), Requests (active, queue), KV
      cache (pages + bytes, hit rate, window full/slim), Memory
      (metal, accounts table), Model (context window/bound,
      weights, quantization, modalities), System (health, uptime,
      device, SSD). `style.css`: section titles, accounts table,
      ellipsis for long values.

## Verification
- go test (fixture now carries the new fields), build, typecheck,
  E2E mock → section state flows.
