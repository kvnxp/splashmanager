# Task: Per-model type tag (llm | vlm | embeddings)

## Goal
The model detail modal gains a "Type" select (LLM / VLM / Embeddings, default
Auto) persisted per model. The launch honors the tag: mlx-serve runs a pure
LLM with the vision encoder disabled (`--no-vision`) to save memory, a VLM
with vision enabled (default), and embeddings as-is.

## Subtasks
- [x] 1. Store + API: `OverrideModelType = "model_type"` override key,
      `ModelTypes()`, `GetModelType`, `SetModelType` in
      `app/store/store.go` + `app/splash/client.go`.
- [x] 2. Launch mapping in `app/splash/engine_launch.go`: `model_type` →
      mlx-serve flags (`llm` → `--no-vision`).
- [x] 3. Frontend: Type select in the model detail modal
      (`app/src/views/models.ts`), persisted via the override.
- [x] 4. mygo bindings regeneration + Go tests for the launch mapping.
- [x] 5. Verify (build, tests, tsc) and move the task file to
      `docs/task/complete/`.
