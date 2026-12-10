# Fix: RAM estimates include selected draft weights

## Goal
Make the model RAM estimate account for a selected local draft model across
Splash, mlx-serve, and llama.cpp, while not counting unsupported DSpark or
missing draft paths.

## Subtasks
- [x] 1. Extend `MemoryMeta` with `draft_bytes` and `draft_kind`; return the
      selected draft's disk size for an explicit local draft path.
- [x] 2. Apply engine rules: llama.cpp accepts GGUF drafts (DFlash, DFlash2,
      DSpark and plain); mlx-serve only accepts verified DFlash/DFlash2/other
      local drafts and skips DSpark; Splash skips DSpark and family defaults
      remain unknown.
- [x] 3. Pass the effective engine to `ModelMemoryMeta` and add draft bytes to
      the RAM estimate, label, GPU limit, and llama.cpp CPU-KV branch.
- [x] 4. Add Go tests for explicit GGUF/file/dir drafts, missing drafts,
      DSpark exclusion, and no double count for main-model weights.
- [x] 5. Run Go tests, typecheck, and web build; move this fix file to
      `docs/fix/complete/`.
