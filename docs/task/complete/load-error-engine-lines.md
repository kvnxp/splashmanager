# Task: Load-error modal shows the engine's own error lines

## Goal
When a Load fails, the error modal must show the lines the engine actually produced (e.g. Splash's `error: cannot prepare …: only Muse Glimmer's fractional_q4 draft loads quantized weights`), not just the generic "all engines failed — splash: failed to stay up" summary. The modal and its multiline rendering already exist and `run()` already keeps the engine output tail in `lastErr`, but the terminal failure paths overwrite `lastErr` with the summary alone. Preserve the tail in those summaries so `ProcessError` (and therefore the modal) always carries the engine lines. Small change → placeholder `1.6.0` → `1.7.0`.

## Subtasks
- [x] 1. Failure message helper (`app/splash/process.go`)
      `failureMessageLocked(modelID)`: the all-engines summary plus the last 8 non-empty engine lines from the current `lastErr` (skipping `$` command echoes) when a tail exists. Used by every terminal-failure overwrite.
- [x] 2. Wire into the terminal paths (`app/splash/process.go`)
      `fallbackAfterFailure` (exhausted branch and the post-handoff `startChain` failure) and `loadFailed` (exhausted branch) set `lastErr` via the helper instead of the bare summary.
- [x] 3. Tests (`app/splash/process_test.go`)
      Helper: tail preserved, `$` lines skipped, line cap honored, no tail → bare summary. Finalizer: `fallbackAfterFailure` with a prepare-error tail keeps both the summary and the engine line in `lastErr`. Existing `TestLoadFailedPreservesErrorThroughStop` and `TestRunStreamsEngineOutput` must keep passing.
- [x] 4. Bump the version
      Placeholder `1.6.0` → `1.7.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 5. Verify and close the task
      `go vet` + targeted Go tests, move this file to `docs/task/complete/`, commit and push to `dev`.
