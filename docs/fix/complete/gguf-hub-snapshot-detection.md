# Fix: GGUF hub snapshot detection

## Goal
Detect split GGUF models in nested Hugging Face hub snapshots without mistaking vision projectors or auxiliary GGUF files for the main model.

## Subtasks
- [x] 1. Fix GGUF v3 boolean metadata alignment in `app/store/scan.go`.
- [x] 2. Exclude `mmproj` and `imatrix` auxiliary GGUF files from model detection.
- [x] 3. Prevent snapshot roots containing only auxiliary GGUF files from being classified as model directories.
- [x] 4. Add focused GGUF header alignment coverage and verify the real Qwen4 cache.
