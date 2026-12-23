# Task: App self-update from GitHub releases

## Goal
When a new SplashManager release exists on GitHub, the app alerts from the notifications bell/panel like engine updates do, and can install the update itself: download the release's `.app` zip, verify its SHA-256 against the release `SHA256SUMS`, swap the app bundle (keeping a backup), and reopen updated. A confirmation modal warns the app will close and reopen before anything is downloaded. If this copy of the app can't replace itself (not running from a writable bundle), the flow falls back to opening the GitHub release page. Large change → placeholder version bumps `0.5.0` → `1.0.0` (integer rule).

## Subtasks
- [x] 1. Go: version detection + latest-release check (`app/splash/appupdate.go`)
      `AppVersion` reads `CFBundleShortVersionString` from the own bundle's `Info.plist` (exe under `<bundle>.app/Contents/MacOS/`); `LatestAppRelease` fetches `GET /repos/{owner}/{repo}/releases/latest`, parses tag/assets (zip + SHA256SUMS + html_url); numeric semver compare. `AppUpdateInfo` API returns `{current, latest, html_url, writable}` (latest empty = no update; writable probes the bundle's parent dir). Release base URL and version/writable probes are package vars so tests can stub them.
- [x] 2. Go: install flow (`InstallAppUpdate`)
      Errors synchronously when not in a writable bundle. Otherwise, in a goroutine like engine installs: download the zip to a temp dir with progress logs, verify SHA-256 against the release checksums, extract with `ditto`, write a detached swap script (waits for this PID to exit, moves the current bundle to a backup, copies the new bundle in, opens it, and restores the backup if the new copy is not running after a few seconds), launch it detached, then quit the front app so the script can swap and reopen.
- [x] 3. Regenerate bindings and add the notifications card (`app/src/app.ts`)
      `bun run generate` for `appUpdateInfo`/`installAppUpdate`. `checkAppUpdate` runs on the engine-check cadence (startup, 5 min, visibility); a pending app update renders as a card in the notifications panel (Dismiss persisted per version in localStorage, Release notes, Update) and counts into the bell badge. Update opens a confirmation modal ("will close and reopen updated"); when the copy isn't writable the modal offers the release page instead.
- [x] 4. Publish the `.app` zip in releases (`.github/workflows/release.yml`, `docs/release.md`)
      After the build, `ditto -c -k --sequesterRsrc --keepParent` the bundle to `splashmanager-<version>-arm64.zip`, include it in `SHA256SUMS` next to the DMG, and attach it to the GitHub release. Note the new asset in the release runbook.
- [x] 5. Tests for version parsing, comparison and release fetching
      `app/splash/appupdate_test.go`: plist version extraction, semver compare table, latest-release JSON parsing against an httptest server, and the install guard error when not running from a writable bundle.
- [x] 6. Bump the version
      Placeholder `0.5.0` → `1.0.0` (large change, integer rule) in `app/mygo.config.ts` + `README.md`.
- [x] 7. Verify and close the task
      gofmt + `go vet` + targeted Go tests, YAML validation of the workflow, typecheck + web build, bindings diff sanity, move this file to `docs/task/complete/`, then commit and push to `dev` (no merge/tag/release unless asked).
