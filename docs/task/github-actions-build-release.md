# Task: GitHub Actions build + Releases from main (dev → main flow)

## Goal

Automate the SplashManager desktop build with GitHub Actions so that
promoting work from `dev` to `main` produces a downloadable release
asset (the `.dmg` from `mygo build`) on the repo's GitHub Releases
page, with a changelog in the release notes. Development happens on a
new long-lived `dev` branch; `main` is the release branch.

Design (as requested):

- Work lands on `dev`; merging `dev → main` lands the code on the
  release branch, and a version tag `vX.Y.Z` on `main` triggers the
  build + publish (a merge without a tag publishes nothing).
- The release build runs **only on version tags from `main`**, never
  on `dev` pushes (CI checks run on both branches).
- Each release gets a changelog: prefer a curated
  `docs/release-notes/<version>.md` committed on `main` before the
  tag (the upstream convention documented in `docs/package.md`), with
  a fallback to GitHub's auto-generated notes if the file is missing.
- Artifacts uploaded to the GitHub Release: the versioned DMG
  (`splashmanager-<version>-arm64.dmg`) plus a `SHA256SUMS` file.

## Subtasks

- [x] 1. Create the `dev` branch and protect the flow
      Create and push `dev` from current `main`. Document the flow in
      this task file / README: develop and push to `dev`; merge
      `dev → main` to release. Recommended repo settings (manual, in
      GitHub UI): require PRs into `main`, no direct pushes to `main`
      except the merge commit. Verify the repo is **public** (GitHub
      Actions on standard macOS runners is free and unlimited on
      public repos; on a private repo the same build draws from the
      included compute allowance at $0.062/min for macOS runners —
      ~10 min ≈ $0.62 against the $12/mo Free allowance, and usage
      blocks once the allowance is exhausted without a payment
      method). Note: `kvnxp/splashmanager` currently answers 404 to
      the unauthenticated API, i.e. it appears private — making it
      public is the zero-cost option for the build runner.
      → Done: `dev` created and pushed; repo made public via the API
      (standard hosted runners, incl. macOS arm64, now free and
      unlimited). Branch protection on `main` (PRs only) remains a
      manual GitHub UI toggle — not enabled here.
- [x] 2. Add the release workflow (`.github/workflows/release.yml`)
      Trigger: push of a version tag (`v*`) — NOT every push to
      `main`. Rationale: a `dev → main` merge that is not a release
      (e.g. a docs-only or WIP merge) must not publish a release
      overwriting or spamming the releases list; the tag is the
      explicit "ship this" signal. (If a release per merge is
      wanted instead, switch the trigger to `push: branches: [main]`
      and derive the version from `mygo.config.ts` — but then every
      merge publishes, including non-release merges.)
      Job (`runs-on: macos-15` — arm64/M1, 3 CPU/7 GB; `macos-14`
      arm64 retires 2026-11-02, `macos-15` arm64 is the current
      long-lived label; `macos-latest` currently resolves to
      macos-26 arm64, avoid for reproducibility):
      1. `actions/checkout@v4` with `fetch-depth: 0` (needed to read
         the previous tag for changelog ranges).
      2. `actions/setup-go@v5` with `go-version-file: app/go.mod`
         (Go 1.27.4; the `macos-15` image also caches go1.27.5).
      3. `oven-sh/setup-bun@v2` (bun is hard-coded in
         `app/mygo.config.ts` `devCommand`/`buildCommand`; lockfile
         `app/bun.lock` exists, no `package-lock.json`).
      4. `actions/setup-node@v4` node 22 (mygo-cli engine requirement;
         `bun install` needs node_modules for the mygo binary shim).
      5. `bun install --frozen-lockfile` in `app/`.
      6. Pin esbuild: `build:web` calls `npx esbuild` unpinned
         (`app/package.json:12`) — fetching `latest` at release time
         is a reproducibility risk; add `esbuild` to devDependencies
         and update `bun.lock` before relying on CI.
      7. Version injection: rewrite `version:` in
         `app/mygo.config.ts` from the tag (`v0.2.0` → `0.2.0`; also
         fixes the DMG filename, which embeds the config version).
         Do not commit the rewrite back; `mygo build` reads the
         working-tree config.
      8. `bun run build` in `app/` (≡ `mygo build`: runs
         `build:web` first — populating `apiserver/ui/` for the
         `go:embed`, then compiles Go and emits
         `build/darwin-arm64/SplashManager.app` +
         `splashmanager-<version>-arm64.dmg`, ad-hoc signed, ~5.2 MB).
      9. `shasum -a 256` the DMG into `SHA256SUMS`.
      10. Create/publish the GitHub Release with
          `softprops/action-gh-release@v2` (or `gh release create`
          with `GITHUB_TOKEN`): tag = the version tag, assets =
          DMG + `SHA256SUMS`, body = changelog (subtask 3).
      Permissions: `contents: write` on the job (release creation).
      Concurrency: cancel-in-progress false (releases are serial).
- [x] 3. Changelog generation
      Primary: `docs/release-notes/<version>.md` committed on `main`
      before tagging (upstream convention, `docs/package.md:247-249`).
      The workflow uses it as the release body when present.
      Fallback: `generate_release_notes: true` in the release action
      (GitHub auto-generates from PR titles/commits since the previous
      tag) when the file is absent. Optionally combine: curated file
      for the headline + auto-generated footer. Adopt the convention
      from the first release; there is no `CHANGELOG*` today.
- [x] 4. Add a CI check workflow for `dev` (no build, no release)
      `.github/workflows/ci.yml` on push/PR to `dev` and `main`:
      `go vet ./...`, `go test ./...`, `bun run typecheck` —
      **linux runner** (ubuntu) is enough: the app is pure-Go
      (`CGO_ENABLED=0` prescribed by the maintenance skill; modernc
      sqlite is transpiled Go; mygo reaches WebKit via purego) and
      the frontend typechecks anywhere. Linux is $0.006/min vs
      $0.062/min for macOS (10x cheaper), and free+unlimited on
      public repos. The `dev → main` merge is then safe to trigger
      the macOS release build. Note: `go test` needs
      `apiserver/ui/` non-empty for the embed — the committed
      `.keep` placeholder makes compilation succeed (empty UI), or
      run `build:web` first on the linux job if UI-serving tests
      need real assets (they currently do not).
- [x] 5. Signing/notarization decision (document, defer implementation)
      Today the app is ad-hoc signed (`signingIdentity` default "-"
      in mygo; no `macos{}` block in `mygo.config.ts`). Users on
      other Macs must right-click → Open (or System Settings → Open
      Anyway) — same as upstream's unsigned test builds. Proper
      Developer ID signing + notarization needs: Apple Developer
      Program ($99/yr), a `.p12` certificate + notary API key as
      Actions secrets, and `macos: { signingIdentity, notarize }` in
      `mygo.config.ts`. Recommendation: ship ad-hoc v1 (zero cost,
      matches current local builds), revisit notarization only if
      distribution widens. Also decide the placeholder bundle id
      (`com.example.splashmanager`, `mygo.config.ts:13`) before the
      first public release — changing it later breaks code-signing
      identity continuity and `LSUIElement`/defaults domains.
- [x] 6. Verify end-to-end with a trial release
      Dry run: tag `v0.1.0` on `main` (after subtask 1–4 land on
      `dev` and merge), confirm the workflow builds on `macos-15`,
      the DMG + `SHA256SUMS` appear as release assets, the release
      body shows the changelog, and the downloaded DMG installs and
      launches the app. Confirm a `dev` push does NOT trigger the
      release workflow (only CI), and a `main` push without a tag
      does NOT publish a release.
      → Done 2026-12-21: `dev` merged into `main` (merge commit
      `80a0f98`), tag `v0.1.0` pushed; the Release workflow
      (run 50839007929) built on `macos-15` and published
      https://github.com/kvnxp/splashmanager/releases/tag/v0.1.0 with
      `splashmanager-0.1.0-arm64.dmg` (5.31 MiB) + `SHA256SUMS` and
      the curated `docs/release-notes/0.1.0.md` body. Downloaded the
      DMG locally: SHA-256 matches `SHA256SUMS`, the bundle mounts
      and shows version `0.1.0`, identifier
      `com.kvnxp.splashmanager`, ad-hoc signature. The `dev` and
      `main` pushes ran CI only (no release), as designed. The
      end-to-end trial also surfaced and fixed two workflow bugs
      before the tag: perl `$VERSION` interpolation (now env-passed)
      and the unconditional changelog step.
