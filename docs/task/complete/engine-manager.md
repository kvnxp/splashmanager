# Task: Engine manager in Settings → Engine

## Goal
The Engine section manages the Splash engine runtime the app runs, modeled on
`engine/install-m1-smart.sh`: show the latest available version, download
and install or update engines from the release source, list/switch/remove
installed versions, and install from a local `.tar.gz` picked in a file
browser. Engines install under the app data dir
(`~/splashmanager/engines/<version>` + `current` symlink) and installing or
switching repoints the app's `splash_path` at the new engine.

## Subtasks
- [x] 1. Go engine manager (`app/splash/engines.go`)
      Engines root under `store.DataDir()`; tar.gz extraction with
      strip-components-1 + path-traversal guard; version from the archive
      file name (`splash-<v>-arm64-macos26.tar.gz`), falling back to the
      archive's `release.json`; quarantine xattr strip. API: `LatestEngineVersion`
      (GitHub releases/latest, 5 s budget, empty + error offline),
      `InstalledEngines` (list, sizes, current flag, newest first),
      `InstallEngineFromArchive`, `BrowseArchive` (native picker → install),
      `InstallEngineWeb` (async: download with % progress in the log, sha256
      verification against the published `.sha256`, install),
      `EngineInstallStatus` (phase string the UI polls), `SetCurrentEngine`,
      `RemoveEngine` (refuses the current one). Installs repoint
      `splash_path` through `pm.SetBinaryPath`.
- [x] 2. Tests (`app/splash/engines_test.go`)
      Fake release archives built in memory: install → current symlink +
      splash_path persisted + list entry; second install switches current;
      removing the current one is refused; `SetCurrentEngine` switches;
      `LatestEngineVersion` and the web install (happy path + checksum
      mismatch) against `httptest` servers.
- [x] 3. UI (Settings → Engine)
      Updates card: latest version (or offline), Download & install,
      Install from archive (picker), install status polled while busy.
      Installed-engines card: one row per version with size, Current badge,
      Use and Remove actions. Regenerate `src/mygo.ts`, typecheck, build.
- [x] 4. Disable Download & install when the latest is already on disk
      In the Engine section, when the latest version appears in the
      installed list (or an install is running) the button is disabled and
      labeled "Installed" — re-enables once that version is removed.
- [x] 5. Engine selector in the main Engine card
      The top card now carries a dropdown to pick the engine the app runs:
      one option per managed version (current marked), the current external
      runtime as `custom: <path>`, and `Other… (browse)` for any runtime
      (replaces the Change button once managed engines exist).
- [x] 6. Removing the current engine is a flow, not an error
      `RemoveEngine(current)` now switches the app to the newest remaining
      managed version (returning it), or — when it was the last one — drops
      the `current` symlink, unsets `splash_path` (the app shows "No engine
      configured"; the next first run auto-installs). The UI confirm states
      the outcome before asking, and the toast reports the switch.
