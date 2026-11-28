# Task: Engine port option + free-port auto-pick

## Goal
`splash serve` fails when its port is held by another process
(Errno 48, Address already in use). The Engine section gains a Port option,
and a model load that finds its port busy picks the next free one, repoints
the app's connection (poller, relay, Splash URL setting) at it, and says so
in the Logs view.

## Subtasks
- [x] 1. Pick a free port at load
      In `app/splash/process.go` `LoadModel`, resolve the serve port through
      a new `enginePort()`: parse host+port from the client base, and when
      the port is in use on that host scan the next 49 ports for a free one
      (net.Listen probe). On a switch, repoint `svc.client` and persist
      `splash_base`, and log "port N in use — using M". Error when nothing
      near the port is free. Cover with a unit test (occupy a port, expect
      the next free one, expect the base repointed and persisted).
- [x] 2. Surface the port in Settings
      Add `API.SplashBase()` (current base URL) in `app/splash/client.go`,
      regenerate `app/src/mygo.ts`, and in `app/src/views/settings.ts` add a
      Port row to the Engine section (number input, saves through the
      existing setSplashBase) and make the Network section's Splash URL input
      show the real saved URL instead of the hardcoded 8000.

      Also fixed a latent crash found while testing: the engine log sink
      (`SetStore`) called `s.logs.Push` without the nil check that
      `pushLog` has, so any log line before `SetLogs` was wired segfaulted.
      It now routes through `pushLog`.
