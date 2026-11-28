# Task: live request progress banner on the dashboard

## Goal
Show what the engine is doing right now: a card at the top of the
Dashboard with the model name and, per active request, a progress bar
(prefill: prompt_processed/prompt_tokens; decode: generated_tokens/
max_new_tokens) with the processed/total/left tokens and the request
age.

## Subtasks
- [x] 1. Fix the active_requests decode bug
      The engine sends `"priority": "normal"` (string), the struct had
      `int` — with any active request the whole /status decode fails and
      the dashboard drops to "Waiting for /status…" exactly while a
      generation runs. `ActiveRequest.Priority` → string; fixture and
      test updated with the real value.
- [x] 2. Live banner
      `app/src/views/dashboard.ts`: full-width banner above the metric
      grid — model name, one row per active request (phase badge,
      `.progress` bar: prefill/decode determinate, queued/waiting and
      decode without max_new_tokens indeterminate, processed/total/left
      tokens, age). Idle → muted "no active requests".
      CSS in style.css reusing `.progress`/`.progress-bar`.

## Verification
- go test (schema v8 fixture now carries an active prefill request with
  string priority), build, typecheck, E2E mock serving an active
  prefill/decode request through /status → banner state present.
- [x] 3. Multiple requests: one labeled row per request (phase + engine id), stacked top to bottom
