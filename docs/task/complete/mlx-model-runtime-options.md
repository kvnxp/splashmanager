# Task: Per-model MLX-serve runtime options

## Goal
Let each model customize the MLX-serve `--prefill-chunk` and `--ple-gpu` launch options without relying on global engine settings.

## Subtasks
- [x] 1. Add per-model PLE GPU and prefill chunk controls
      Extend the model details modal with MLX-serve-only controls, persistence, and restart tracking.
- [x] 2. Map per-model values to the MLX-serve launch arguments
      Pass `--ple-gpu` when enabled and pass `--prefill-chunk` from the model override; remove the global MLX prefill setting UI.
- [x] 3. Add launch tests and verify the implementation
      Cover enabled/default PLE GPU and model-specific prefill behavior, then run Go tests and the web build.
