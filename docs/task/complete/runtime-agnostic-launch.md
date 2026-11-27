# Task: Runtime-agnostic Splash launch

## Goal
SplashManager must work with any Splash runtime installation, whether it is a
source/release checkout (with the `splash` shell wrapper) or a packaged runtime
like `/Applications/Splash.app/Contents/Resources/splash/` (no wrapper — the
entry point is `install/launcher.py` with the vendored `python/bin/python3`).
Both ship the same engine (`engine/splash`, `serve-native`); the engine alone
cannot serve HTTP, so every launch goes through the runtime's `launcher.py`
exactly like the official Splash.app does.

## Subtasks
- [x] 1. Rework `launcherFor` (app/splash/process.go) into a resolver that
      accepts: the `splash` wrapper script, `install/launcher.py`, the engine
      binary (`engine/splash` or `build/splash`, Mach-O), a runtime root
      directory, or a `Splash.app` bundle; and returns the command (python +
      `install/launcher.py` args when no wrapper). Python resolution:
      `root/.venv/bin/python`, `root/python/bin/python3`, then system
      python3.12–3.14. Symlinks resolved first.
- [x] 2. Tests for the resolver (fake trees: checkout with wrapper, packaged
      root without wrapper, engine Mach-O pointing at each, .app bundle,
      clear error when no launcher can be found).
- [x] 3. Update the error message and the Settings → Engine description so
      users know any of those paths is accepted.
