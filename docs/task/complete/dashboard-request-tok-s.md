# Task: per-request tok/s under the progress bars

## Goal
Under each live-request progress bar, show the request's throughput
(tok/s), derived second to second from consecutive /status samples of
the same request (Δ processed tokens / Δ request age).

## Subtasks
- [x] 1. Per-request rate + layout
      `app/src/views/dashboard.ts`: module-level map
      requestId → {processed, ageMs}; rate = Δtokens/Δage between
      samples (null without a previous sample or dt < 50 ms). Shown
      first in the stats line, which moves under the bar (row becomes
      a 2-column grid: badge | bar + stats). Stale ids pruned.

## Verification
- Build + typecheck; E2E mock with an incrementing prefill request:
  processed/age advance between polls (the rate's inputs).
