# Task: RAM estimator for model + context (all engines)

## Goal
Loading gpt-oss GGUF with a forced 131072 context blew up memory (the KV
cache at 4 sequences × 131072 tokens × F16 dwarfs the weights). The model
modal must show a live estimate — model weights + KV cache at the chosen
context vs the Mac's RAM — so the user can tune the context before loading.
Works for all engines; the geometry (layers, KV heads, head dim) comes from
the GGUF header / MLX config.json at scan time, and the KV bytes-per-elem
from the currently selected quantization in the modal.

## Use cases
- User edits Max context → the estimate under the field updates:
  "≈ 11.2 GB modelo + 16.4 GB KV (4 seq) ≈ 27.6 GB de 28 GB RAM".
- Over ~85 % of physical RAM → the line turns red.
- Engine / KV quantization changes recompute the estimate (bytes/elem:
  f16/bf16 = 2, 8-bit = 1.0625, 4-bit = 0.5625; sequences: mlx-serve GGUF = 4,
  else 1).
- Auto context → estimate against the model's native window when known.

## Subtasks
- [x] 1. Store: `Model.Meta` (JSON: layers, kv_heads, heads, key_len,
      value_len, native_ctx) + column migration; scan fills it from the
      GGUF header (`{arch}.block_count`, `attention.*`, `{arch}.context_length`)
      and from MLX config.json (`num_hidden_layers`, `num_key_value_heads`,
      `head_dim`, `max_position_embeddings`).
- [x] 2. API `ModelMemoryMeta(modelID)` — meta + physical RAM
      (`syscall.SysctlUint64("hw.memsize")`).
- [x] 3. Frontend: estimate line under Max context, recomputed on
      context/kv/engine changes, red past 85 % of RAM.
- [x] 4. mygo bindings; tests (GGUF geometry extraction, migration);
      verify (build, tests, tsc) + task file → `docs/task/complete/`.
