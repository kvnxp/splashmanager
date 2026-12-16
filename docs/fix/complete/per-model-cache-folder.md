# Fix: Per-model cache folders

## Goal
Each served model keeps its own cache: inside the cache root a subfolder
named after the model is created, and the engine's `--cache-dir` points at
that subfolder instead of the shared root.

## Subtasks
- [x] 1. Per-model cache dir (`app/splash/process.go`)
      `modelCacheDirName` flattens a model id into a folder name
      (`unsloth/Qwen4…` → `unsloth__Qwen4…`, characters outside
      [A-Za-z0-9._-] become `_`, empty → `model`); `buildServeArgs` joins it
      onto the resolved `cache_dir` (configured root or `<DataDir>/cache`)
      when the persistent cache is on.
- [x] 2. Tests (`app/splash/process_test.go`)
      Updated the `--cache-dir` expectations to include the model subfolder;
      added `TestBuildServeArgsCachePerModel` (custom root + subfolder) and
      `TestModelCacheDirName` (sanitization cases).
- [x] 3. Docs
      Settings → Cache dir description and `docs/architecture.md` mention the
      per-model subfolder. Cache stats / clear already walk the root
      recursively, so subfolders are counted and cleared with it.
- [x] 4. Verify
      `go test ./splash/ ./apiserver/`, `gofmt` clean, `bun run typecheck`,
      `bun run build:web`, `bun run build`.