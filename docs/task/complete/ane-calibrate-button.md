# Task: ANE calibration status and button in Settings → Engine

## Goal
In Settings → Engine (Splash card), show whether the ANE FFN
split is calibrated — last calibration time and record count —
with a “Calibrate ANE” button that re-runs the engine's
calibration (`splash serve --recalibrate-ane`) at the next engine
(re)load. The engine remembers splits as `remembered-<hash>`
files under `splash-ane/` of the macOS per-user cache directory
(`getconf DARWIN_USER_CACHE_DIR`, NOT `~/Library/Caches`); the
newest record's mtime is the last calibration.

## Subtasks
- [x] 1. Backend: status scan + one-shot calibrate API
      In `app/splash/engines.go`: `AneCalibrationInfo` (calibrated,
      last_at RFC3339 from the newest `remembered-*` mtime, record
      count, pending) scanning
      `<DARWIN_USER_CACHE_DIR>/splash-ane` (getconf, memoized,
      stubbable for tests) and `CalibrateAne`, which persists the
      one-shot launch option `ane_calibrate_once=1` (refusing when
      `ane=off`), reloads the serving model in the background when
      one is loaded, and returns the updated info. In
      `process.go`: `buildServeArgs` appends `--recalibrate-ane`
      when the one-shot key is set, and `loadLocked` clears it
      from the store once consumed by a launch.
- [x] 2. Settings UI row in the Splash card
      Regenerate bindings (`bun run generate`); in
      `app/src/views/settings.ts` add the “ANE calibration” row
      (status text + Calibrate ANE button, disabled while queued)
      in both branches of the Splash card (no engine configured
      and configured), below the chip/source row.
- [x] 3. Verify and push
      `go vet` + targeted tests (record scan with stubbed cache
      dir, pending/one-shot, `ane=off` refusal, serve args carry
      `--recalibrate-ane` once and never the raw key), full
      `CGO_ENABLED=0 go test ./...` (skipping the pre-existing
      environment-bound `TestCacheStatsAndClear` locally),
      `bun run typecheck`, `bun run build:web`; commit and push
      `dev` (no Actions on dev pushes by design — CI covers it at
      the next merge to `main`).
