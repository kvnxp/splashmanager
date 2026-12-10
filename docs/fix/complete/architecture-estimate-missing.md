# Fix: architecture estimator missing metadata

## Goal
Stop the RAM estimator from showing "missing architecture data" for MLX
models whose geometry is stored in nested config blocks or named with a
different key, while keeping an explicit unavailable state for custom
architectures that cannot be inferred safely.

## Subtasks
- [x] 1. Add recursive MLX config geometry extraction: top-level fields first,
      then `text_config`, `llm_config`, `language_config`, and nested config
      objects. Support aliases for layer/head/context/key-size fields.
- [x] 2. Remove stale `"estimación no disponible"` for models with valid nested
      geometry; return a data-quality message only for genuinely missing,
      corrupt, or unsupported custom geometry.
- [x] 3. GGUF fallback: rescan or rebuild meta from a real GGUF header,
      including split shards and malformed/incomplete headers.
- [x] 4. Add Go tests for nested MLX geometry, alias fields, missing nested
      fields, corrupt config, GGUF incomplete header, and split shards.
- [x] 5. Run `go test ./...`, `bun run typecheck`, `bun run build:web`; move
      this fix file to `docs/fix/complete/`.
