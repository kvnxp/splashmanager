# Task: engine fallback to default and per-load engine choice

## Goal
A model whose pinned engine is not installed loads with the default engine
(Settings → Engine) instead of failing. The Models row also offers "Load
with…", which opens a modal listing the installed engines grouped by
category (Splash, MLX-serve, llama.cpp) and loads the model with the chosen
one for that load only (the per-model override is not changed).

## Subtasks
- [x] 1. Backend: a pinned engine that is not installed is dropped for this
      load and the default engine chain is used (`app/splash/process.go`
      `load`). Update `TestPinnedEngineDoesNotFallBack` to the new rule.
- [x] 2. Backend: `LoadChoice` + `ProcessManager.LoadModelWith` override the
      engine (and llama.cpp runner) in memory for one load; `API.LoadModelWith`
      exposes it (`app/splash/client.go`), bound in `app/src/mygo.ts`.
- [x] 3. Frontend: "Load with…" row button and `engineChoiceModal` grouped by
      category (`app/src/views/models.ts`); the load reuses the watched
      `doLoad` flow.
- [x] 4. Tests: Go tests for fallback and per-load choice; typecheck and
      build web; `go test ./...`.
- [ ] 5. Move this file to `docs/task/complete/`.
