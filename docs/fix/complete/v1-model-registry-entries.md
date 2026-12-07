# Fix: executable-only v1 model registry entries

## Goal
Ensure `/v1/models` reports meaningful executable model IDs and hides auxiliary tokenizer/codec repositories.

## Subtasks
- [x] 1. Resolve MLX models in HF cache snapshots to their `org/repo` ID.
- [x] 2. Exclude tokenizer and auxiliary MLX configurations from scans and `/v1/models`.
- [x] 3. Add regression tests and run the Go suite.
