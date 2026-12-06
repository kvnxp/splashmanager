# Fix: Qwen4 Engram per-model option

## Goal
Add a llama.cpp per-model Engram option that maps to `--ple` and lets users replace Qwen4's bundled Engram table with a downloaded precision variant.

## Subtasks
- [x] 1. Add `llama_ple` to llama.cpp launch arg mapping.
- [x] 2. Add "Engram table" to the model modal Serve options, visible for llama.cpp only.
- [x] 3. Add focused launch test covering `--ple` and default omission.
- [x] 4. Verify Go and frontend builds, then move this fix to `docs/fix/complete/`.
