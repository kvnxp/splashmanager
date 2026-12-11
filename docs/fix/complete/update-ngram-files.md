# Fix: Update modal excludes ngram/draft auxiliary GGUF variants

## Goal
An update modal for a GGUF model must not auto-select every Ngram/Engram
draft variant. Only the installed quantization plus required configs gets
selected; DFlash/DSpark/Engram/Ngram GGUFs remain optional.

## Subtasks
- [x] 1. Split weight files into required auxiliary files and optional
      draft/projector files (engram, ngram, dflash, dspark, mmproj).
- [x] 2. Default selection includes only the matching quantization and required
      auxiliary files; no giant optional model/draft bundle.
- [x] 3. Quantization picker still lists only base model quantizations, not
      Engram/DFlash/DSpark variants.
- [x] 4. Update tests for Qwen4 Engram repo and 114 GB false-selection.
