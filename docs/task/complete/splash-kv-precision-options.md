# Task: Splash KV precision options in model configuration

## Goal
Answer and close the gap between what Splash actually exposes for KV/state
precision and what SplashManager's per-model configuration offers. TurboQuant
and the asymmetric `--kv-k-bits`/`--kv-v-bits` flags from external MLX
ecosystems do not exist in Splash (the engine rejects them:
`unrecognized arguments: --kv-k-bits 8 --kv-v-bits 3`), so they must never be
passed. Instead, every real Splash precision flag must be configurable
per-model where the documented plan says it belongs, with the RAM estimator
matching the effective plan.

Real Splash flags (docs/server.md): `--kv-format {int8,bf16}` (default int8),
`--state-format {fp32,bf16}` (default fp32), `--cached-states {int8,exact}`
(default int8), `--activations {auto,bf16}` (default auto),
`--max-concurrent-requests` (default 4), `--sparse-kv-memory` (default auto),
`--verify-rows {auto,all}` (default auto), `--ple-memory` (default auto),
`--expert-memory` (default auto), `--max-memory` (machine-general, Settings).

## Subtasks
- [x] 1. Audit current per-model Splash fields in the model modal
      (app/src/views/models.ts) and the launcher catalog
      (app/splash/process.go serveFlags) against docs/server.md and
      docs/task/complete/per-model-options.md. Verify kv_format is already
      per-model with estimator bytes/elem 1.0625 (int8) / 2 (bf16).
      Result: present — kv_format, state_format, expert_memory, ple_memory
      (+ ANE, max_context, idle_release). Missing per-model: cached_states,
      activations, max_concurrent_requests, sparse_kv_memory, verify_rows
      (launcher already mapped them; verify_rows was Settings-only).
      --max-memory stays machine-general in Settings.
- [x] 2. Add the missing per-model Splash fields to the model modal:
      Cached states (`cached_states`: Default=int8 omitted, `exact`),
      Activations (`activations`: Default=auto omitted, `bf16`),
      Max concurrent requests (`max_concurrent_requests`: 1-8 or Default),
      Sparse KV memory (`sparse_kv_memory`: Default=auto omitted, size via
      Custom), Verify rows (`verify_rows`: Default=auto omitted,
      `all`). All Splash-only, hidden for mlx-serve/llama.cpp like the
      existing kv_format/state_format/expert_memory/ple_memory fields, and
      registered in collectFlags + SERVE_FIELDS so changes dirty-mark and
      auto-save correctly.
      Files: app/src/views/models.ts.
- [x] 3. Wire any missing store keys and launcher mappings
      (app/store/store.go Override constants, app/splash/process.go
      serveFlags) so the new fields are emitted as the real Splash flags,
      while unknown keys such as `kv_k_bits` stay rejected from argv
      (existing closed-catalog behavior preserved; serveFlags already had
      all five mappings, only the Override constants were added).
      Files: app/store/store.go, app/splash/process.go (no change needed).
- [x] 4. Tests and verification: Go tests for the new serve args
      (cached-states exact, activations bf16, max-concurrent-requests,
      sparse-kv-memory size, verify-rows all) and for unknown-flag rejection;
      run `go test ./...`, typecheck and web build. Move this file to
      docs/task/complete/ only when all subtasks pass.
      Files: app/splash/process_test.go. Result: TestBuildServeArgsSplashPrecisionOptions
      covers defaults-omitted, the five spelled flags, and kv_k_bits/kv_v_bits
      rejection; `go test ./...`, `bun run typecheck`, `bun run build:web` and
      `go build ./...` all pass.
