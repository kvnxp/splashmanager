# Fix: live-row rates smoothed + honest fallbacks

## Goal
Cards keep their averages (by design). The live per-request rows
are the realtime view and need to read as realtime rates:
- Splash decode: raw Δ between polls oscillates (0 ↔ 2×) when
  the engine flushes token counts in bursts; first poll is blank.
  → EMA-smooth the sampled rate; fall back to the engine's
  current decode batch rate on the first sample.
- Splash prefill fallback (`done/age`): age includes queue wait
  and done advances in 2048-token chunks → sawtooth. → average
  since the request was first seen (Δdone/Δage), no queue time.
- llama.cpp decode: tg_3s only exists after 100 tokens, so early
  rows show a fake `0.0 tok/s`. → estimate from Δ slot n_tokens
  between polls (EMA); show `—` until any signal exists.

## Subtasks
- [x] 1. Splash rows: EMA decode rate + batch-rate first-sample
      fallback; prefill fallback = since-first-seen average.
- [x] 2. llama.cpp decode row: slot Δn_tokens EMA rate before
      tg_3s exists; `—` instead of `0.0 tok/s`.
- [x] 3. Verify (typecheck + build:web), bump placeholder, commit,
      push dev.
