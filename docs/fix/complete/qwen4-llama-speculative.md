# Fix: llama.cpp speculative decoding options

## Goal
Expose the Qwen4 llama.cpp speculative and multi-GPU controls shown in the model settings UI.

## Subtasks
- [x] 1. Add per-model speculative decoding type mapping to `--spec-type`.
- [x] 2. Add tensor/row split mode mapping to `--split-mode`.
- [x] 3. Add reasoning budget mapping to `--reasoning-budget`.
- [x] 4. Surface the fields in the llama.cpp model modal and verify launch/test/build behavior.
