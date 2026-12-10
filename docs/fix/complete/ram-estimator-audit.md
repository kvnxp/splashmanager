# Fix: RAM estimator use-case audit

## Goal
Make the RAM estimate match the effective launch plan for Splash, mlx-serve,
and llama.cpp across per-model values, engine general values, Qwen4 defaults,
draft weights, split GGUFs, mmproj/PLE files, and KV/weight offloading.

## Subtasks
- [x] 1. Backend: add effective memory metadata fields and resolved paths for
      the selected engine: main-weight bytes, draft bytes, mmproj bytes,
      PLE bytes, split GGUF total, and KV-offload/GPU-offload flags.
- [x] 2. Splash: default KV format int8; bf16 doubles KV bytes. Keep state,
      PLE, expert, ANE and max-memory rules separate from weight/KV totals.
- [x] 3. mlx-serve: effective KV quant (off/4/8), GGUF uses 4 sequences;
      mlx models use 1 sequence. Weight totals include draft only for
      supported DFlash/DFlash2 local drafts; DSpark adds zero.
- [x] 4. llama.cpp: effective values include general settings overridden by
      per-model values. Qwen4 defaults: context 8192, KV 8-bit, parallel 4,
      unified KV on. Add explicit `llama_parallel`, KV quant, GPU layers,
      CPU-MoE, mmproj and `-nkvo` handling.
- [x] 5. Split GGUF: sum every matching shard, not just the first. Draft
      directory resolves to the chosen GGUF and sums only that file. Missing
      files add zero and mark a warning.
- [x] 6. Frontend: use one effective engine plan and recompute on engine,
      context, KV, parallel, GPU-layers, KV-offload, draft and mmproj changes.
      Show GPU weights, CPU/system weights, KV, draft/mmproj separately.
- [x] 7. Backend metadata: live files win over stale cached `m.Meta`; malformed
      cached metadata falls back to live config/header; split shards and
      missing/corrupt files return zero or unavailable geometry explicitly.
- [x] 8. Tests: Go cases for Splash int8/bf16, mlx off/4/8, llama Qwen4 defaults,
      split shards, draft, mmproj, PLE, CPU KV, partial GPU and stale/malformed
      metadata.
- [x] 9. Verify `go test ./...`, `bun run typecheck`, `bun run build:web`;
      move this fix to `docs/fix/complete/`.
