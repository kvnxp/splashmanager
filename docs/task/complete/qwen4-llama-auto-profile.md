# Task: Qwen4 llama.cpp automatic profile

## Goal
Detect Qwen4 GGUF models in llama.cpp and apply Unsloth's validated default launch parameters while preserving explicit per-model overrides.

## Subtasks
- [x] 1. Detect Qwen4 in `launchLlamaCpp` from model ID and GGUF metadata path.
- [x] 2. Apply Qwen4 defaults: context 8192, parallel 4, unified KV, 8-bit KV cache, flash attention, MTP+Ngram speculative decoding, draft 2, Ngram match 24/min 48/max 64, context checkpoints 6, mmap+mlock, Jinja and vision projector.
- [x] 3. Add Ngram, fit, fit-target, reasoning, reasoning-preserve, load-mode and no-context-shift override mappings.
- [x] 4. Keep explicit per-model values higher priority than automatic Qwen4 defaults.
- [x] 5. Add launch tests for Qwen4 defaults and override precedence.
- [x] 6. Run backend/frontend verification and move this task to `docs/task/complete/`.
