# Fix: Router resilience during frontend development

## Goal

The router must be a background daemon independent of the app/frontend:
resetting the app while developing the frontend must not cut the API.
Two gaps were found live (the router died mid-session with no respawn, and
its logs were lost because it inherited the app's pipes):

- [x] 1. Self-healing respawn: `splash/routerctl.go` gains
      `EnsurePeriodic()` — throttled to 10 s, it re-spawns the daemon when
      the API port has no listener. An owned daemon that has not been
      reaped (tracked via a `done` channel closed by its `Wait` goroutine)
      is never raced; a dead one is respawned after two consecutive failed
      probes, so a router rebinding after an `api_port` change (briefly
      unreachable) is not fought by a second daemon. Wired in `main.go`
      with a dedicated 5 s ticker (independent of engine ticks, which stop
      when no engine runs — exactly when the router must still serve).
- [x] 2. Detached logs: the router's stdout/stderr now go to
      `~/splashmanager/router.log` (append) instead of the app's pipes —
      the daemon outlives the app, and inherited dead pipes lose its logs
      (they made the mid-session death undiagnosable).
- [x] 3. Verification: `go build/vet/test` green; live hot-reload picked
      the changes and the router served end-to-end on 8080 (`/health` with
      `X-Splashrouter`, `/v1/models` 200 with Bearer, `/` the Vite page
      with the injected shim via the registered dev port, `/shim.js`,
      `/auth`); independence proven with an isolated router instance whose
      state named a dead app pid and the live engine: it kept serving
      `/health` and `/v1/models` through 3+ exitWatch ticks — the
      app-frontend-reset scenario no longer cuts the API.