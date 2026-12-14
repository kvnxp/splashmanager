# Task: Auto-retry on stalled warmup load

## Goal
When loading a model (especially Qwen4-35B with a draft on RAM-limited Macs),
the engine can stall mid-warmup ("Warming up · N of M") because the memory
governor denies reservations while host headroom is zero. The user currently
works around it by hand (unload → load until it sticks). Automate that:
detect a stalled warmup and retry the load automatically, bounded, without
ever changing the user's model settings (context stays whatever the user set,
even if it does not fit in RAM).

## Subtasks
- [x] 1. Add a warmup-stall watchdog in `app/splash/process.go`: while a load
      attempt is starting/warming, if the warmup step counter (N of M) has not
      advanced for a fixed stall window (3 min), kill the attempt and retry
      the same load (bounded: 2 retries). Reuses existing stop/load machinery;
      overrides and launch options are untouched — the context stays whatever
      the user set.
      Notes: the retry re-runs `loadLocked` (the engine chain is consumed by
      `startChain`, so a bare restart would find it empty); `run()` is told
      via `warmStallState.kill` not to restart a killed engine (its own retry
      loop would race the watch's relaunch); the retry counter lives on the
      manager (`stallRetries`) so a fresh watch per attempt cannot reset it;
      the watch only fires when the engine announced warmup steps (warmM > 0)
      so a slow cold start is never mistaken for a stall.
- [x] 2. Surface retries in the app log: "warmup stalled at N of M steps —
      retrying the load (1/2)" and "…giving up on the load" when the budget
      runs out; final failure behavior unchanged when retries are exhausted.
- [x] 3. Unit tests in `process_test.go` (retry fires; bounded give-up after
      max retries; unannounced warmup never retried). `go test ./...`,
      `go vet ./...` and `npm run build:web` all pass.
- [x] 4. Move this file to `docs/task/complete/` when done and verified.