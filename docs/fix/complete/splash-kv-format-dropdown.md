# Fix: Splash KV format dropdown duplicate

## Goal
Remove duplicate or misleading KV-format choices for Splash. There is one
real setting, `--kv-format`: `int8` (8-bit, engine default) or `bf16`.

## Subtasks
- [x] 1. Replace the splash KV dropdown with exactly two options: Default
      (omit `--kv-format`, int8), and bf16. Keep the existing `int8` override
      API key for compatibility, but do not expose it as a second 8-bit option.
- [x] 2. Fix RAM estimator: empty/default means int8 (1.0625 bytes/elem),
      bf16 means 2 bytes/elem. Remove the misleading duplicate in messages.
- [x] 3. Add UI/Go tests for default, int8, bf16, and legacy int8 persisted
      values.
- [x] 4. Run Go tests, typecheck/build, and move this fix file to complete.
