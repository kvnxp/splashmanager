# Task: ModelScope parity + update safety (disk space, orphan cleanup)

## Goal
ModelScope models are second-class today: their "revision" is the
literal string `master`, so the check can never tell current from
stale (after one app download stamps `master` it never flags again;
external downloads flag forever), the settings modal shows no OID or
dates, and the update modal has no diff and no changelog.

Verified live against the ModelScope API (public model
`Qwen/Qwen2.5-0.5B-Instruct`, unauthenticated):

- `GET /api/v1/models/{id}` → `Revision` (always `master`),
  `LastUpdatedTime`, `CreatedTime` (unix seconds).
- `GET /api/v1/models/{id}/repo/files?Revision=master&Recursive=true`
  → per file: `Path`, `Size`, `Sha256`, `Revision` (commit that last
  touched the file), `CommitMessage`, `CommittedDate` (unix).
- `GET /api/v1/models/{id}/commits?PageNumber&PageSize` → real commit
  history: `Data.Commit[]` with `Id`, `Message`, `CommittedDate`.

Design: a ModelScope model's identity is its **file manifest**
(sorted `path+size+sha256` from the listing). The manifest digest
(sha256 hex) plays the role of the HF revision OID everywhere the
UI already expects one; the full manifest is stored at download
completion and powers check comparisons, the update diff, and the
bounded changelog (stop at a commit id present in the old manifest's
per-file revisions).

The same task closes the two remaining update-safety gaps found in
the lifecycle audit: no free-disk check before a multi-GB update,
and files removed by the new revision being left behind silently.

Not in scope: storing manifests for HF models (trees at the recorded
revision already give exact diffs); deriving the provider of
externally-downloaded ModelScope plain-layout folders (no folder
provider concept exists — such models need an app download or a
manual provider stamp first).

## Subtasks
- [x] 1. Carry ModelScope file hashes through the listing parser
      `app/splash/downloads.go` (`listModelScopeFiles` at
      `/repo/files`): extend the raw struct with `Sha256`, `Revision`,
      `CommittedDate`, `CommitMessage`; add `Sha256` to
      `ProviderFile` and fill it (HF LFS already carries its oid
      where available). `Enqueue` then records sha256 for MS files
      too, so downloads get integrity verification for free.
      Test: stub listing JSON → parsed files carry hashes/dates.
- [x] 2. Store the manifest: add `manifest TEXT` to `models` via
      `ensureColumns` (`app/store/store.go`, pragma-idempotent like
      the existing columns); `Model.Manifest` tagged `json:"-"`
      (internal only). New `SetModelRevisionManifest(id, provider,
      revision, manifestJSON)` (supersets `SetModelRevisionProvider`:
      stamps provider+revision, clears `update_available`, sets the
      downloaded-at time). Digest helper: sha256 over sorted
      `path\0size\0sha256\n` lines of blob entries.
      Test: store roundtrip + digest stability/order-independence.
- [x] 3. Stamp manifests on download completion
      (`DownloadManager.recordDownloadedRevision`,
      `app/splash/dlmanager.go`): for ModelScope jobs, fetch the
      listing at the job revision, build manifest+digest, stamp via
      subtask 2; HF path unchanged. Best-effort like today (failure
      leaves the old behavior). Test with stubbed `msRepoURL`
      listing: registry row ends with digest revision + manifest.
- [x] 4. ModelScope check + download info use the manifest
      - `CheckModelUpdates` (`downloads.go`): MS branch fetches the
        listing, digests it, `Available = m.Revision != digest`
        (legacy `master`/empty therefore flags once, honestly);
        `CurrentRevision`/`Revision` carry digests. HF unchanged.
      - `ModelDownloadInfo`: MS `CurrentRevision` = digest computed
        from the stored manifest (legacy rows without one resolve to
        `""`), `RevisionDateMS` from `LastUpdatedTime` (info call)
        or max per-file `CommittedDate`.
      Tests: matching manifest → not available; changed file →
      available; download-info dates/OID from fixtures.
- [x] 5. ModelScope update modal data (`ModelUpdateInfo` MS branch):
      diff stored manifest vs live listing (added/modified by
      sha256-or-size/removed, download bytes), `NewRevision` =
      remote digest, `NewDateMS`, and a bounded changelog from
      `/commits` stopping at a commit id in the old manifest's
      per-file revision set (fallback: recent commits, unbounded, as
      today). Empty legacy manifest → existing diff-unavailable
      fallback UI. Tests: diff correctness + changelog bound.
- [x] 6. Free-disk guard: `API.FreeSpace(path)` via
      `golang.org/x/sys/unix.Statfs` (already an indirect dep;
      `go mod tidy` promotes it). Update modal gains a "Free disk"
      row; when `download_bytes > free`, the row warns and the
      Update button is disabled with an explanatory title.
      Test: temp dir reports > 0; missing path errors.
- [x] 7. Opt-in orphan cleanup: files the new revision removed are
      listed (already in the modal diff); add a default-off checkbox
      "Remove N obsolete files after updating". Plumbing:
      `DownloadJob.RemovePaths` + `Enqueue`/`API.DownloadFiles`
      parameter (validate: relative, no `..`, inside the download
      dir), threaded through `openRepoDetail` options; on successful
      finish the manager removes exactly those paths before rescan.
      Tests: validation rejects escapes; removal helper deletes only
      listed in-folder files.
- [x] 8. Served-model unload shortcut + startup check:
      - Update modal: when the model is loaded, offer "Unload first"
        (calls `unloadModel`, then the user confirms the update;
        keep the restart note row).
      - `app/src/app.ts`: run `checkModelUpdates` once per launch
        (alongside the engine-update timer's first tick), toast the
        count when > 0; list seeding (previous task) shows badges.
- [x] 9. Verify and ship: regenerate bindings (`npm run generate`),
      `go build ./...`, `go vet ./...`, `go test ./...`,
      `npm run typecheck`, `npm run build:web`; commit(s) and push
      `dev` (placeholder already at 1.35.0; bump by the usual rule
      if this lands as its own push).
