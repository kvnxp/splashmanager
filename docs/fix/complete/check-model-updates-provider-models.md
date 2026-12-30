# Fix: Check for updates finds no provider-backed models

## Goal
"Check for updates" in Models toasts "No provider-backed models found"
even when every local model was downloaded from a provider. Root cause
chain, traced end to end:

- `CheckModelUpdates` (`app/splash/downloads.go`) treats a model as
  provider-backed only when its registry ID contains `/`.
- The scan derives `org/repo` IDs only from the HF hub cache layout
  (`models--org--repo/snapshots/<sha>`, `hfHubRepoID` in
  `app/store/scan.go`). Models anywhere else — including
  `<folder>/<org>/<repo>`, which is exactly where app downloads land
  (`DownloadJob.downloadDir`) — get the bare folder name as ID and
  empty provider/revision.
- `Store.SetModelRevisionProvider` exists for recording provider data
  after a download but has no callers, and `ReplaceFolderModels`
  deletes + re-inserts scanned rows, so any recorded provider/revision
  would be wiped by the next rescan anyway.

Verified against the live registry: all 16 models have bare-name IDs
and empty provider/revision, so the check skips every one and returns
an empty list.

## Subtasks
- [x] 1. Check-side repo derivation
      `CheckModelUpdates` resolves the remote repo as: the model ID when
      it is `org/repo`, else `<org>/<repo>` from the model's path
      relative to a configured folder (exactly two levels). Loose
      folder-root models stay skipped. Extend `TestCheckModelUpdates`.
- [x] 2. Record and preserve provider metadata
      `ReplaceFolderModels` carries a prior row's provider/revision
      (and update badge, when the scan found neither) over a rescan
      that found none, keyed by path. Download completion records the
      downloaded provider + remote revision
      (`SetModelRevisionProvider`) after its rescan, resolving the
      remote revision via a helper shared with the update check.
- [x] 3. Verify and ship
      `go build ./...`, `go vet ./...`, `go test ./...`; architecture
      doc touch where provider-backed models are described; commit
      and push `dev` (version stays 1.34.0, already bumped this cycle
      and unreleased).
