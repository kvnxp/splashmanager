# Task: model update check and update action

## Goal
Add a Check for updates button beside Rescan in Models. It checks provider
repositories for models already downloaded locally, reports whether an update
is available, replaces the Load with action with Update for affected rows,
and downloads the updated files into the existing model folder.

## Subtasks
- [x] 1. Persist model update metadata: provider, repo/revision, last checked
      revision or commit SHA, and whether an update is available.
- [x] 2. Backend: `CheckModelUpdates` scans each local provider-backed model,
      asks HuggingFace/ModelScope for its latest revision/file SHA, and returns
      an update map; local models with no provider repo are skipped.
- [x] 3. Backend: `UpdateModel(modelID)` downloads the updated selected files
      through the existing DownloadManager queue, preserving user quantization
      selection and local model folder.
- [x] 4. UI: add Check for updates beside Rescan; show loading/progress and
      model update badges; remove Load with from model rows.
- [x] 5. UI: update action appears instead of Load/Load with only for models
      with an available update; download starts the update flow.
- [x] 6. Tests for provider revision lookup, local-only skip, update found,
      no update, failed provider request, and download queue reuse.
- [x] 7. Verify Go tests, typecheck/build, docs, and move task to complete.
