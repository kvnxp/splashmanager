# Task: GGUF scanner fix for the HF hub cache layout

## Goal
Scanning the new `~/models/unslothStudio/hub` folder (HF hub cache layout
`models--org--repo/snapshots/<hash>/*.gguf`) produced wrong models: ids were
the commit hash, family/quant were empty, and split-shard-only repos were
missed. The scanner must name these models `org/repo` and read
family/quant from the GGUF header or filename.

## Subtasks
- [x] 1. ID derivation: walk up from the gguf path to the HF cache repo dir
      (`models--org--repo`) → id `org/repo`; fall back to the dir name
      (`app/store/scan.go`).
- [x] 2. Metadata: family from the header's `general.architecture`, quant
      from the filename token (Q4_K_M, IQ4_XS, …) falling back to the
      header's `general.file_type` enum.
- [x] 3. Split-shard-only repos: pick the first shard file when no
      standalone gguf exists.
- [x] 4. Skip HF cache internals (`blobs`, `refs`) during the walk.
- [x] 5. Tests for the hub layout + split-only repo; verify (build, tests)
      and move the task file to `docs/task/complete/`.
