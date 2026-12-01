# Task: engine-dependent model config fields

## Goal
The model modal shows fields that do not exist in the selected engine (splash
KV is int8/bf16 vs mlx-serve's off/4/8 quantization; state/expert/ple are
splash-only; mlx-serve adds kv-attn-mode, the GGUF engine selector and the
embedding ceiling). Fields appear/disappear with the Engine select, values
of hidden fields survive the swap, and the launch maps every mlx-serve knob.

## Subtasks
- [x] 1. Go: launchMLXServe mappings — `idle_release → --idle-evict-secs`
      (600/1800/3600; off/"" omit), `draft_path → --drafter`,
      `kv_quant → --kv-quant 4|8`, `kv_attn_mode → --kv-attn-mode` (only
      with quant), `embedding_max_length → --embedding-max-length`,
      `gguf_engine → --engine ds4|llama` (auto/"" omit) + argv tests.
- [x] 2. Frontend: new fields (kv_quant, kv_attn_mode, embedding_max_length,
      gguf_engine) with the exact values from the spec; visibility rules
      keyed on data-field attributes — splash-only fields hidden on mlx-serve
      and vice versa, kv_attn_mode only with quant 4|8, embedding_max_length
      only with Type=embeddings, gguf_engine only for GGUF models
      (`app/src/views/models.ts`).
- [x] 3. Restart-required flow covers the new fields; verify (build, tests,
      tsc) and move the task file to `docs/task/complete/`.
