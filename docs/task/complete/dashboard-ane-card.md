# Task: Show ANE (Neural Engine) status on the Dashboard

## Goal
The Splash engine reports ANE FFN splitting in `/status` (`ane_ffn`: state, share, cumulative `ane_ms`/`evaluations`, `split_commands`, `reruns`), but SplashManager neither parses it nor shows it — the user had to read raw status JSON to verify the Neural Engine was working (samples showed state `split`, 51.3% of FFN rows on the ANE, `ane_ms` growing ~24 s across samples, 0 reruns). Surface it on the Dashboard's Performance section (Splash path; mlx-serve already has its own ANE card) so ANE activity is visible at a glance. Feature → placeholder `1.8.0` → `1.9.0`.

## Subtasks
- [x] 1. Parse `ane_ffn` (`app/splash/status.go`)
      `AneFfn` struct (state/share/minimum_rows/reason/split_commands/reruns/ane_ms/evaluations) + `Status.AneFfn *AneFfn` (nil when unreported).
- [x] 2. Pin the decode (`app/splash/status_test.go` + `testdata/status_v8.json`)
      Add an `ane_ffn` object (values from a real capture) to the fixture and assert every field in `TestStatusDecodesSchemaV8`.
- [x] 3. Type it and card it (`app/src/mygo.ts`, `app/src/views/dashboard.ts`)
      `AneFfn` interface + `Status.ane_ffn: AneFfn | null`; Performance section gains an ANE card when present: value `"<share> FFN"` in split state (else the raw state), subtitle with cumulative ANE time, evaluations, split commands and reruns.
- [x] 4. Bump the version
      Placeholder `1.8.0` → `1.9.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 5. Verify and close the task
      `go vet` + `go test ./splash/ -run TestStatusDecodesSchemaV8`, `npm run typecheck` + `npm run build:web`, move this file to `docs/task/complete/`, commit and push to `dev`.
