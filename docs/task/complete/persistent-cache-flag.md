# Task: persistent-cache flag syntax (version-aware)

## Goal
The engine rejects `--persistent-cache on` on 1.7.3+ (`action="store_true"`,
argparse: `unrecognized arguments: on`), while older engines take the spelled
value. Emit the right form without hardcoding a version table: ask the
engine's own argparse.

## Subtasks
- [x] 1. Emit `--persistent-cache` as a bare flag
      `buildServeArgs` (app/splash/process.go) appended `flag, v` for every
      mapped key; `persistent_cache` now appends the flag alone (the
      "only on needs the flag" skip kept). Fixes the crash loop seen on
      engine 1.7.3-m1.1.
- [x] 2. Probe the engine's argparse once, memoized per launcher
      `persistentCacheTakesValue(bin, launchArgs)`: runs
      `serve --persistent-cache on --model probe/probe --model-dir
      /nonexistent --port 1` (20 s timeout) and reads the complaint —
      "unrecognized arguments" ⇒ bare flag, anything else ⇒ spelled value.
      `probe/probe` passes the model format check so the unknown-token
      report is not shadowed by an earlier positional error. Memoized in
      `probeCache` keyed by launcher; the probe runs once per engine
      install. Empty probe output defaults to the bare flag.
- [x] 3. `buildServeArgs` takes `persistentTakesValue bool`
      Appends `"on"` after the flag only when the probed engine takes the
      spelled value. `LoadModel` passes the probe result.
- [x] 4. Tests + real-engine verification
      `TestPersistentCacheTakesValue` (fake bare/value launchers),
      `--persistent-cache on` added to the banned list, value-form case in
      `TestBuildServeArgsDefaults`. Probe argv verified against the real
      1.7.3-m1 checkout launcher (0.1 s, "unrecognized arguments: on").
      Full `go test ./...` green.
