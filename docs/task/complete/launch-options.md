# Task: Launch options — General settings + per-model params

## Goal
Add every launch option from the app-ui.md catalog, split into:
- **General** (Settings → General, first submenu) — machine-wide flags applied to the server launch
- **Per-model** (model detail modal, Serve options) — flags describing the loaded model

Also fix the serve command: the binary is `serve-native MODEL_DIRECTORY MAX_CONTEXT|auto MAX_MEMORY_BYTES|auto [MAX_CACHE_DISK_BYTES]` with flags, not `serve --model`.

## Subtasks
- [x] 1. Store: general launch options as `launch_options` JSON KV + override flag keys
- [x] 2. ProcessManager: serve-native invocation with positional args + general + per-model flags
- [x] 3. Settings → General submenu (first) with Server / Engine-performance / Memory & cache cards
- [x] 4. Model modal: max-context, expert/ple/sparse-kv memory (kv/state formats moved to General)
- [x] 5. Build + verify

## Split (from app-ui.md, filtered to the engine's real CLI)
General: max-memory, max-cache-disk, max-cache-disk-writes, persistent-cache, cache-dir, idle-release, idle-sleep, max-concurrent-requests, activations, relaunch-context, decode-share, verify-rows, ane, ane-ffn-share, ane-ffn-minimum-rows, prefill-mode, prefill-bound-ms, prefill-bound-scope, contended-prefill-rows, kv-window-trim, max-image-patches, kv-format, state-format, cached-states
Per-model: max-context, expert-memory, ple-memory, sparse-kv-memory
Not in the CLI (skipped, noted in reply): host, port, allowed-host/origin, api-key (server-side), no-webui, language-only, served-model-name, announce-served-name, default-reasoning-effort, thinking-*, sampling-default, request-timeout, queue-size, max-request-size, max-image-pixels, kv-spill, ane-calibration (one-shot), sampling temperature.
