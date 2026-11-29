# Task: Delete a model (files + registry)

## Goal
The Models list row gets a trash button (right of Load) that, after a
confirm dialog, deletes the model's files from disk and its registry
entry — guarded so only a model directory inside a configured folder is
ever removed.

## Subtasks
- [x] 1. Go: guarded delete
      `store.DeleteModel(id)` and `store.DeleteOverride(id)`. New
      `API.DeleteModel(id)` in `app/splash/client.go`: refuses a serving
      model; resolves the registry path and requires it to be strictly
      inside a configured folder (the folder itself and paths outside are
      refused — a bare GGUF scanned from a folder root has Path = the
      folder, which must never be deleted); `os.RemoveAll` (a symlinked
      model dir removes the link, not the target), then removes the
      registry row and any override.
- [x] 2. UI: trash button + confirm dialog
      `app/src/views/models.ts`: icon-only trash button in `rowActions`,
      right of Load/Retry; it opens a confirm modal (model id, size,
      path, "permanently deleted") with Cancel / Delete; on confirm calls
      `API.deleteModel` and refreshes the list, errors as a toast.
      Regenerate `src/mygo.ts`.
- [x] 3. Tests + verify
      `client_test`-style coverage in the splash package: a model dir
      inside a folder is deleted (disk + registry), the folder itself is
      refused, a path outside all folders is refused, a serving model is
      refused. `go build ./...`, `go test ./...`, `bun run typecheck`,
      `bun run build:web` green.
