# Fix: Dashboard decode-gaps wording and Splash prefix-cache card

## Goal
Two dashboard values mislead, found while analyzing live Splash status samples: (1) the "Decode gaps" card prints "all clear" whenever no cause exceeds 0 ms — but the engine reported a 131 ms p50 gap with every cause at zero (unattributed), so the card contradicted itself; measured gaps without causes must read "unattributed", reserving "all clear" for no measured gap. (2) Splash prefix-cache figures (`cache.hit_rate`, `cache.reused_tokens`) are parsed end-to-end but never shown on the Splash dashboard (only mlx-serve has a Cache section) — in the samples: hit rate 0 with 1,344 probed hit tokens and 0 reused, invisible in the UI. Add the Cache section in its canonical slot (Performance → Requests → Memory → Cache → Model → System). Small fix → placeholder `1.9.0` → `1.10.0`.

## Subtasks
- [x] 1. Honest gaps text (`app/src/views/dashboard.ts`)
      `causesText`: attributed causes when any exist; else "unattributed" when a gap p50 was measured; else "all clear".
- [x] 2. Splash Cache section (`app/src/views/dashboard.ts`)
      Between Memory and Model: "Prefix hit rate" card (`cache.hit_rate`, "—" when null) with reused-token count as subtitle.
- [x] 3. Bump the version
      Placeholder `1.9.0` → `1.10.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 4. Verify and close the fix
      `npm run typecheck` + `npm run build:web`, move this file to `docs/fix/complete/`, commit and push to `dev`.
