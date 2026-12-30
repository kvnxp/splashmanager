# Task: show downloaded revision OID and dates in model settings

## Goal
The model configuration modal (details, General tab identity line)
shows what is actually on disk: the provider repo, the revision OID
that was downloaded, the revision's publication date on HuggingFace,
and the local download date (newest file mtime in the model folder).
Recorded revisions come from the registry (app downloads, HF hub cache
scans); unrecorded ones (plain clones downloaded elsewhere) are
resolved live against HF HEAD when the local folder matches it
exactly, and degrade to repo-only when not.

## Subtasks
- [x] 1. Backend `API.ModelDownloadInfo(modelID)`
      `app/splash/downloads.go`: repo via `providerRepo`, recorded
      revision or live resolution (HEAD sha + tree size/config-blob
      match), HF commit date via `/commits/<sha>`, downloaded date
      from the newest file mtime under the model path. Tests with a
      stubbed HF server (recorded, resolved, and unresolved cases).
- [x] 2. Frontend identity line
      `app/src/views/models.ts`: async probe (like the caps badges)
      fills the identity row with repo · OID (short, full in title) ·
      revision date · downloaded date; "OID not recorded" when the
      revision stays unknown. Regenerate `src/mygo.ts` bindings.
- [x] 3. Verify and ship
      `go build ./...`, `go vet ./...`, `go test ./...`,
      `npm run typecheck`, `npm run build:web`; commit and push `dev`
      (version stays 1.34.0, already bumped this cycle and unreleased).
