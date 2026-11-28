# Task: The app-installed engine is the engine

## Goal
The engine the app installs is the engine the app runs: on first run the app
installs the latest release itself, the "no engine" state offers that same
install, and a real end-to-end check proves the app-installed runtime
resolves and serves.

## Subtasks
- [x] 1. First run installs the engine itself
      In `app/main.go`, when `splash_path` is unset (fresh install), start
      `InstallEngineWeb("")` in the background and note it in the log
      stream. The Engine section then shows the progress and, on success,
      the app already points at the app-installed engine
      (`applyCurrentEngine` wires `splash_path`).
- [x] 2. "No engine configured" offers the app install
      In the Engine section's no-engine state (settings.ts), add an
      "Install latest" button beside Change, starting the same web install.
- [x] 3. E2E: install the real release and serve through it
      Gated test (`SPLASH_E2E=1`) in `app/splash/engines_test.go`: download
      and install the real latest release through `InstallEngineWeb`,
      resolve the installed engine with `launchCmd`, and smoke it with
      `serve --help`. Run it once for real.
