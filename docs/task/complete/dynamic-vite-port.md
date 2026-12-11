# Task: Dynamic Vite port

## Goal

Vite currently binds a fixed port (5173, `strictPort`) that conflicts when
something else holds it. Instead, the first dev run picks a random free port
(~50000+) and registers it in the app DB; every later run reuses the
registered port. The port must reach all three consumers consistently: the
Vite server, the MyGo window (`devUrl`), and the router's web proxy
(`dev_url` in router.json).

## Subtasks

- [x] 1. Shared module `app/devport.ts`: `resolveDevPort()` reads the
      `vite_port` setting from `~/splashmanager/splashmanager.db` (meta
      table, WAL, `node:sqlite` — works under node ≥23 and bun). A
      registered port is the single source of truth and is trusted as-is:
      hot reloads and Vite's config-watch restarts re-evaluate the config
      while Vite runs, and the process holding the registered port *is* the
      registered Vite — re-picking there (the original "busy → re-pick"
      plan) desyncs devUrl, dev_url and Vite, as observed live. Only the
      first run picks a random free port in [50000, 60000) (dual-stack
      bind-probe: Vite binds `::1` on some setups), persists it (creating
      the meta table if absent), and returns it. A stale registration
      fails loudly via `strictPort` instead of drifting silently. Runs
      before the Go app exists, so it tolerates a missing DB and concurrent
      writers (busy_timeout). Imports use the explicit `.ts` extension
      (node ESM type-stripping requires it).
- [x] 2. `app/mygo.config.ts`: function config (`defineConfig(env => …)`);
      for `command === "dev"` compute `devUrl` from `resolveDevPort()`,
      otherwise keep the static fallback (build/generate don't need it).
      Verified with the CLI's own evaluation snippet (node,
      `MYGO_CONFIG_FILE`/`MYGO_CONFIG_OUT`/`MYGO_CONFIG_COMMAND`).
- [x] 3. `app/vite.config.ts`: `server.port` from `resolveDevPort()` when
      vite runs `serve` (build skips it), `strictPort` kept so a port taken
      between resolve and bind fails loudly instead of diverging from
      devUrl. Verified live under bun (Vite bound the registered port).
- [x] 4. Go side: `splash/routerctl.go` builds `dev_url` from the
      `vite_port` setting (`http://localhost:<port>`, fallback 5173) instead
      of the `RouterDevURL` constant, so the router proxies the web to the
      actual Vite port. Verified live: router.json `dev_url` tracked the
      registered port within one poll tick.
- [x] 5. `start.sh`: dropped the separate `npm run dev:web` (Vite 8's
      command-lock already refuses a second dev server for the project, and
      `mygo dev` runs Vite via `devCommand`); echoes updated (dynamic port,
      registered in the app DB).
- [x] 6. Verification: `go build/vet/test`, `npm run typecheck` green;
      `resolveDevPort` tested directly under node (first run persists
      ~50000+, second reuses; occupied-port re-pick tested pre-trust-rule);
      CLI config evaluation simulated for `dev` (resolves the DB port) and
      `build` (static fallback); live end-to-end through the router:
      `GET /` served the Vite page with the injected shim, `/shim.js`,
      `/auth`, `/health`, `/v1/models` all correct while Vite ran on the
      registered port.