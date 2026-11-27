# Task: Per-model launch options (personal config)

## Goal
Match the official Launch Options card: every model can carry its own personal
launch config (Context length, Concurrency limit, Free memory when idle, KV cache,
State format, Cached states, Expert cache, PLE cache, Sparse KV cache).
Memory limit stays machine-general (Settings → General).

## Analysis (per-model vs general)
Per-model: max-context, max-concurrent-requests, idle-release, kv-format,
state-format, cached-states, expert-memory, ple-memory, sparse-kv-memory.
Not in binary CLI (skipped): language-only ("Text only" toggle) — no
--language-only flag in the engine.
General: max-memory, SSD cache (max-cache-disk, max-cache-disk-writes,
persistent-cache, cache-dir), ANE/perf flags, idle-sleep.

## Subtasks
- [x] 1. store.go: new override keys (concurrency, idle-release, kv/state/cached formats)
- [x] 2. process.go: per-model flags in buildServeArgs
- [x] 3. settings.ts: remove per-model rows from General
- [x] 4. models.ts modal: add dropdown rows for the new per-model options
- [x] 5. Build + verify + docs
