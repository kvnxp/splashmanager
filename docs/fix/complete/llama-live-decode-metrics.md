# Fix: llama.cpp live decode metrics are wrong

## Goal
The llama.cpp dashboard shows wrong live decode numbers. Two root causes:

1. `tokens_predicted_total` / `tokens_predicted_seconds_total` (Prometheus
   `/metrics`) only move when a request **finishes**: llama.cpp updates them
   in `metrics_on_prediction()`, called from the slot's `callback_on_reset`
   → `release()` (server-context.cpp). During generation the counter is
   frozen, so the frontend's per-poll delta shows no live rate while
   generating and a fake spike at completion (whole request's tokens / 2 s
   poll, e.g. ~112 tok/s instead of the real ~22 tok/s).
2. The prefill→decode phase transition is only detected from the
   `prompt eval time` line, which llama.cpp emits at task end
   (`print_timings()`). During generation the only log signal is the
   `n_gen = N, tg = X t/s, tg_3s = Y t/s` line (every 3 s, after 100
   tokens), which was never parsed — so the banner keeps a stale prefill
   row or shows "no active requests" while the engine generates.

Fix: parse the `n_gen`/`tg_3s` lines for the live decode state, clear the
in-flight view when the request finishes (`total time` line), and render the
live decode from the parsed log state instead of the Prometheus delta.

## Subtasks
- [x] 1. `app/splash/llama_request.go`: parse `n_gen = N, tg = X t/s, tg_3s = Y t/s`
      → `Phase="decode"`, `Tokens=N`, `TokS=tg_3s`, `Task` from the line's
      task id; on the `total time` line clear the in-flight view (request
      finished) while keeping the `Last*` fields; update the `Phase` comment.
- [x] 2. `app/src/views/dashboard.ts`: drop `llamaLast` and the
      `predicted_tokens_total` delta logic; banner gets a decode row from the
      parsed request state (`phase === "decode"`: tok/s, tokens generated);
      "Decode (live)" card uses the log-parsed rate.
- [x] 3. Tests + generated types: update `llama_request_test.go` for the new
      semantics (mid-generation decode state, in-flight cleared at finish),
      regenerate/edit `app/src/mygo.ts` for the changed comments.
- [x] 4. Verify: `go build ./... && go vet ./... && go test ./...`,
      `npx tsc --noEmit`; update `docs/architecture.md` rows; move this file
      to `docs/fix/complete/`.