# Fix: Restore model memory estimator

## Goal
Restore the live model weights + KV cache memory estimate in model configuration and keep it visible when registry metadata is missing or stale.

## Subtasks
- [x] 1. Add live GGUF and MLX geometry fallbacks when a model registry row has no usable metadata.
- [x] 2. Update the model configuration estimate so loading and unavailable states are explicit instead of silently blank.
- [x] 3. Verify the fallback with focused tests and run typecheck/build/test checks.
