# Release notes

One file per version: `<version>.md` (e.g. `1.2.0.md`, no `v` prefix).
The release workflow (`.github/workflows/release.yml`, triggered by a
`v<version>` tag on `main`) uses this file as the GitHub Release body
when present; if it is missing, GitHub auto-generates notes from the
merged PRs/commits since the previous tag instead.

Process (see `docs/release.md`):

1. Write this file on `main` before tagging.
2. Tag `v<version>` from the merge commit on `main`.
3. The workflow builds the macOS arm64 DMG, uploads it with
   `SHA256SUMS`, and publishes the release with these notes.

Keep entries short: what changed for the user, grouped by theme
(features / fixes / internal). Commit messages already follow the
repo's long descriptive style — summarize them here, don't copy-paste.
