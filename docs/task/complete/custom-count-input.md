# Task: Custom count/time inputs in model configuration

## Goal
Extend the value+unit Custom experience (docs/task/complete/custom-size-input.md)
to the remaining per-model fields whose Custom still asks for raw numbers
the user must compute or format by hand. Model configuration modal
(app/src/views/models.ts) Custom fields fall into groups:

1. Byte sizes (already value+unit): expert_memory, ple_memory,
   sparse_kv_memory. Settings byte fields already done.
2. Token counts: max_context — Custom asks for raw tokens
   ("e.g. 131072"). Sibling engines accept K/M suffixes binary-style
   (100K = 102400, 1M = 1000000; docs/server.md), so value+unit with
   units ""/K/M storing the exact token count preserves today's values.
3. Durations in seconds: idle_release — Custom asks "seconds (e.g. 300)".
   Splash accepts s/m/h suffixes (90s, 30m, 1.5h); value+unit with
   s/m/h storing seconds keeps presets (600/1800/3600) exact.
4. MiB counts: llama_cache_ram (--cache-ram, MiB) and llama_fit_target
   (--fit-target, MiB per GPU) — value+unit B/K/M/G/T storing MiB, so
   4 G → 4096 MiB.
5. Plain counts (batch sizes, layers, threads, tokens max, rows, budgets,
   llama_kv_unified_per_slot, prefill_chunk, embedding_max_length,
   llama_reasoning_budget): numbers are already human-scale; no unit
   applies. Their Custom stays free text (consider inputmode=numeric
   later; out of scope here).
6. Fractions and paths (ane_ffn_share, ane_split, llama_defrag_thold,
   llama_lora, llama_control_vector, llama_override_tensor, llama_ple,
   llama_mmproj): not numeric counts; unchanged.

## Subtasks
- [x] 1. Generalize the value+unit input: format.ts gains token/duration
      unit tables (TOKEN_UNITS: ""/K/M with K=1024, M=1000000;
      DURATION_UNITS: s/m/h with 1/60/3600) and parse/format helpers
      mirroring parseSizeValue/formatSizeValue; models.ts sizeInput
      generalizes from byte units to (amount, unitLabel, stored) pairs,
      or gains sibling builders per kind. Non-numeric or out-of-range
      input yields "" so the key is removed (engine default).
      Files: app/src/format.ts, app/src/views/models.ts.
      Result: scaledInput builder + tokenInput/durationInput/mibInput
      siblings; choiceField opts.tokens/duration/mib.
- [x] 2. Model modal token counts: max_context Custom becomes
      value + unit (""/K/M) storing exact tokens; presets unchanged,
      ceiling note updated. llama_kv_unified_per_slot also accepts
      tokens — convert it too if the launcher passes the value through
      unchanged (engine_launch.go:298 passes --kv-unified-per-slot v
      as-is, so exact tokens are correct).
      Files: app/src/views/models.ts.
- [x] 3. Model modal duration: idle_release Custom becomes value + unit
      (s/m/h) storing seconds; presets unchanged. Splash idle-release
      accepts s/m/h (docs/server.md); the mlx-serve idle_evict path passes
      the stored seconds through (engine_launch.go:78).
      Files: app/src/views/models.ts.
- [x] 4. Model modal MiB: llama_cache_ram and llama_fit_target Custom
      become value + unit (B/K/M/G/T) storing MiB; round-trip check
      4 G → "4096". Note: unit B means "already MiB" (×1), so a stored
      4096 opens as 4096 B and round-trips exactly.
      Files: app/src/views/models.ts.
- [x] 5. Verify: `bun run typecheck`, `bun run build:web`; check off
      subtasks; move this file to docs/task/complete/.
      Result: typecheck + web build pass; round-trips verified
      (131072 → 128 K; 600 → 10 m; 4 G → 4096 MiB; stored MiB exact).
