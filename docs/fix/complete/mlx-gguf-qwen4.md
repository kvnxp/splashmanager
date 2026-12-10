# Fix: mlx-serve MLX GGUF route for Qwen4

## Goal
Expose mlx-serve's `--mlx-gguf` route in the per-model GGUF engine selector.
Keep it experimental but usable, with an explicit fallback to llama.cpp or
DS4 if MLX GGUF fails.

## Subtasks
- [x] 1. UI: add `MLX GGUF` as an explicit Sí/No control for GGUF models.
- [x] 2. Backend: map `mlx_gguf=on` to `--mlx-gguf`, only for GGUF.
- [x] 3. Default stays No/Auto; no automatic Qwen4 override is made.
- [x] 4. Fallback: mlx-serve with `--mlx-gguf` retains the existing
      engine-failure fallback chain; llama.cpp can serve GGUF normally.
- [x] 5. Tests: argv for MLX GGUF Sí/No, safetensors never receives the flag,
      and existing llama/ds4/Auto routes remain independent.
- [x] 6. Docs and verification: update architecture/docs, run Go tests,
      typecheck/build, and move this fix to complete.
