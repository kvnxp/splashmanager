# Task: Log the launch command line on model load

## Goal
When a model load starts, the Logs view shows the exact command line
(binary + full argv) that launches the Splash runtime, so a failed load can
be checked for missing or wrong flags (e.g. the DFlash `--draft-model`).

## Subtasks
- [x] 1. Log the resolved argv before each start attempt
      In `app/splash/process.go` `ProcessManager.run`, emit one
      `p.logf("$ %s %s", bin, strings.Join(args, " "))` line right before
      `cmd.Start()`, so every start attempt (including backoff restarts) is
      visible in the Logs view.
- [x] 2. Update the stream test for the new line
      `app/splash/stream_test.go` `TestRunStreamsEngineOutput` expects the
      first line of each run to be engine output; adjust it to expect the
      `$ ...` command line first (2 runs x [cmd line + 2 engine lines] = 6).
