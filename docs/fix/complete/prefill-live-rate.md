# Fix: live prefill tok/s uses the engine's per-batch rate

## Goal
The dashboard's live prefill row computed Δprocessed/Δage between ~2 s polls. Splash reports `prompt_processed` in whole 2,048-token chunks (~13 s each), so the sampled rate aliases into spikes at exactly chunk/poll = 2,048/2 = 1,024 tok/s and sticks there until the next chunk — the user saw "1024 t/s" while the engine actually processes ~155 tok/s per chunk (~176 tok/s cumulative). The live prefill row must show the real processing rate: the engine's own per-batch figure (`metrics.current_prefill_batch.tokens_per_second`, renewed per chunk), falling back to the request's cumulative average. Decode keeps the sampled Δ rate (tokens stream continuously, so it is accurate there). Small fix → placeholder `1.7.0` → `1.8.0`.

## Subtasks
- [x] 1. Dashboard live row (`app/src/views/dashboard.ts`)
      `requestRow` takes the engine's current prefill batch rate from `liveBanner`: prefill rows use it when valid (else cumulative `done/age`), decode rows keep `requestRate`. Update the `requestRate` comment (decode-only now).
- [x] 2. Benchmark live rows (`app/src/views/benchmark.ts`)
      Same prefill rate source in `renderLive` (engine batch rate, else cumulative average); decode keeps `rateOf`.
- [x] 3. Bump the version
      Placeholder `1.7.0` → `1.8.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 4. Verify and close the fix
      `npm run typecheck` + `npm run build:web`, move this file to `docs/fix/complete/`, commit and push to `dev`.
