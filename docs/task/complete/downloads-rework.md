# Task: Downloads rework

## Goal
Turn the Download view from a passive top-50 list into a working model
download manager. Today the view only lists models (fixed 50, no search, no
pagination, inert rows); the backend has `ListProviderFiles` and a
synchronous `DownloadModel` that the UI never calls — and it is
fundamental-flawed: blocking call, no progress, no cancel, no resume, no
file selection, it downloads every file in the repo, and it uses the
HuggingFace token for ModelScope downloads (bug). This task makes discovery,
selection, background download with progress/resume/cancel, and library
delivery all work end-to-end.

## Use cases
- Discover: find a model on HuggingFace or ModelScope by name; filter to
  serving formats (GGUF / MLX); sort by downloads / size / recency; page
  through results.
- Inspect: open a repo, see its file list with sizes, understand the total
  size before committing disk.
- Select: download only the needed files — e.g. one GGUF quant + tokenizer +
  configs instead of every quant variant and README.
- Download: run in the background while the user browses elsewhere; see
  per-file and aggregate progress, speed, and ETA; cancel; survive an app
  restart mid-download (resume from partial files).
- Deliver: land in a configured model folder in the library's expected
  layout and appear in Models after a rescan.
- Fail well: gated models say "accept the license on the provider and set a
  token"; 401/404/network errors surface per job; disk space is checked
  before starting; failed jobs are retryable without re-downloading
  finished files.

## Subtasks
- [x] 1. Backend download manager (`app/splash/dlmanager.go`)
      A `DownloadManager` owned by `Service`, replacing the synchronous
      `DownloadModel`: job queue persisted as JSON (`downloads.json` in the
      data dir) so an interrupted download survives restart; states
      queued → downloading → done / failed / cancelled; one active download
      at a time (v1), retries per file with backoff (3 tries); per-file
      progress bytes, aggregate bytes/total, speed, ETA; HTTP Range resume
      from `.part` files (skip files already complete at the right size);
      per-provider tokens (fixes the ModelScope token bug); optional
      sha256 verify for LFS files when the provider exposes it; disk-space
      preflight (free vs selection size, warn threshold); after a job
      finishes, rescan the destination folder into the library
      (`rescanFolder`).
- [x] 2. Manager API surface (bound through mygo)
      `DownloadFiles(provider, repo, destFolder, paths []string)` (enqueue,
      returns job id), `Downloads()` (all jobs with progress for the UI),
      `CancelDownload(id)` (keeps .part for resume), `RetryDownload(id)`
      (only missing files resume), `ClearDownload(id)` (removes from
      history and deletes partials), `DeleteDownload(id, deleteFiles)`
      (also remove the downloaded model dir). Remove the dead
      `API.DownloadModel` binding.
- [x] 3. Provider search + listing
      `ListHFModels(search, sort, page)` → HF `?search=&sort=&limit=`
      (sort downloads/likes/lastModified, `full=false`); add sizes for HF
      rows via the model-info expand parameter where available;
      `ListModelScopeModels(search, sort, page)` → MS `?query=&PageNumber=`.
      Frontend: search box, sort select, GGUF/MLX format filter chips,
      "Load more" pagination.
- [x] 4. Repo detail + download dialog (UI)
      Row click opens a modal: file list (grouped, sizes, the selection
      total), smart preselect — the largest weight group (single .gguf or
      the full shard set) plus config/tokenizer files, auxiliary files
      unchecked; a "Recommended quant" quick action for GGUF repos
      (prefers Q4_K_M/Q6_K style files); destination folder dropdown
      (configured folders, default = first); start button wires into the
      manager; keys modal keeps working and notes which provider the token
      applies to.
- [x] 5. Active downloads UI (`app/src/views/downloads.ts`)
      Section above the tabs: active + recent jobs with progress bars
      (per-job bytes, speed, ETA), cancel / retry / clear / delete actions,
      failed job error text inline; polled like the dashboard metrics while
      the view is mounted. Downloads view keeps HF/ModelScope tabs and adds
      the search/sort/filter/pagination from subtask 3.
- [x] 6. Verify + docs
      `go build ./... && go vet ./... && go test ./... -timeout 180s`,
      `npx tsc --noEmit`, `bun run build:web`; manager unit tests (queue
      persistence, resume math, token-per-provider, retry behavior, state
      transitions); update `docs/architecture.md` and `docs/structure.md`
      rows; move this file to `docs/task/complete/`.

## Out of scope (later tasks)
- Multi-slot parallel downloads (v1: one repo at a time, files sequential).
- ModelScope revision selection / HF branch selection (v1: main/master).
- Engine (Splash/mlx-serve/llama.cpp) downloads — already handled in
  Settings → Engine.
