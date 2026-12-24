# Releasing SplashManager

Releases are built by GitHub Actions (`.github/workflows/release.yml`)
from a version tag on `main`. Nothing is published from `dev` or from
an untagged push to `main`.

## Flow

```
dev (development) ——merge——▶ main ——tag vX.Y.Z——▶ Release page
                              (.dmg + .zip + SHA256SUMS + notes)
```

- Develop on `dev` (push only — no Actions run on `dev` pushes).
  `main` only receives merges.
- A `dev → main` merge by itself publishes **nothing** — the tag is
  the explicit "ship this" signal.

## Cut a release

1. Verify locally on `dev` (`go vet`, `go test`, `bun run
   typecheck`) — no Actions run on `dev` pushes.
2. Merge `dev → main` (PR or direct merge) and make sure the CI
   run on the resulting `main` push is green before tagging.
3. On `main`, write the release notes: create
   `docs/release-notes/<version>.md` (e.g. `docs/release-notes/1.2.0.md`)
   and commit it. This file becomes the GitHub Release body. If it is
   missing, GitHub auto-generates notes from merged PRs instead.
4. Tag the merge commit and push the tag:

   ```sh
   git tag -a v1.2.0 -m "SplashManager 1.2.0"
   git push origin v1.2.0
   ```

5. Watch the **Release** workflow run (GitHub → Actions). It:
   - checks out the tag on `macos-15` (arm64),
   - rewrites `version:` in `app/mygo.config.ts` from the tag
     (working tree only, never committed back),
   - runs `bun run build` (`mygo build`: `build:web` first, then the
     Go compile and DMG),
   - zips the built `.app`
     (`splashmanager-<version>-arm64.zip`, via `ditto`) — the asset
     the in-app self-updater downloads, verifies and swaps in place,
   - writes `SHA256SUMS` for the DMG and the zip,
   - publishes the GitHub Release with the DMG + zip + `SHA256SUMS`
     and the notes from step 3.
6. Verify on the Releases page: assets present, notes correct.
   Download the DMG, install, and launch the app once. Also confirm
   the `.zip` asset is attached — releases without it (pre-1.0.0)
   can't self-update in place; older copies fall back to the
   release page.

## When hosted macOS runners never pick up the job

The Release job waits for a hosted macOS runner; if GitHub never
delivers one (observed Dec 2026: jobs queued 15+ min on both
`macos-26` and `macos-15` with zero steps executed, while the
same build takes ~10 s locally), build and publish from a real
arm64 Mac with the same steps the workflow runs:

1. On the tagged commit: `bun install --frozen-lockfile` and
   `bun run build` in `app/` (the config `version:` already
   matches the tag on `main`).
2. `ditto -c -k --sequesterRsrc --keepParent SplashManager.app
   splashmanager-<version>-arm64.zip` in
   `app/build/darwin-arm64/`, then `shasum -a 256` of the DMG and
   zip into `SHA256SUMS`.
3. Cancel the stuck queued run, create the Release via the
   GitHub API (`POST /repos/<owner>/<repo>/releases` with
   `tag_name`, name `SplashManager <version>`, and the notes file
   as body) and upload the three assets to its `upload_url`.
4. Verify by downloading the published assets and running
   `shasum -a 256 -c SHA256SUMS`.

## Versioning

- Tags are semver with a `v` prefix: `vX.Y.Z` (e.g. `v0.1.0`,
  `v1.2.3`). The workflow strips the `v`; suffixes after `X.Y.Z`
  (e.g. `v1.0.0-rc.1`) are published as prereleases.
- `app/mygo.config.ts` `version:` and the bundle identifier
  (`com.kvnxp.splashmanager`) are the local-dev truth; the release
  workflow overrides the version from the tag for that build only.
  The DMG filename embeds the version
  (`splashmanager-<version>-arm64.dmg`).
- Bump rule for the local-dev placeholder (`app/mygo.config.ts`
  `version:`, mirrored in `README.md`): the agent owns deploy
  versioning and bumps it on every push to `dev` — the user does
  not bump by hand. Small changes and fixes bump the tenths digit
  (minor; patch resets): `0.1.1` → `0.2.0`. Large changes bump the
  integer (major; minor and patch reset): `0.2.0` → `1.0.0`. The
  release tag on `main` matches the placeholder at cut time.

## Signing (current state)

The app is **ad-hoc signed** (mygo default; no `macos{}` block in
`mygo.config.ts`). Windows-style "Open Anyway" applies: on another
Mac the user must right-click the app → Open (or System Settings →
Privacy & Security → Open Anyway) because Gatekeeper has no
notarized signature to check. This matches the current local builds.

Notarization (Developer ID certificate + notary API key as Actions
secrets + `macos: { signingIdentity, notarize }` in the config) is a
separate, deferred decision — it needs an Apple Developer Program
membership ($99/yr). Revisit only if distribution widens.

## CI (no releases)

`.github/workflows/ci.yml` runs on push/PR to `main` only (pushes
to `dev` run no Actions) on a Linux runner: `go vet`,
`go test ./...` (pure Go, `CGO_ENABLED=0`),
`bun run typecheck`. It never builds the `.app`/DMG and never
publishes anything.
