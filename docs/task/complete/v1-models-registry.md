# Task: /v1/models serves the app registry

## Goal
`GET /v1/models` (and `/models`) must list the models registered in the app
— for both OpenAI and Anthropic clients (both dialects use the same path) —
and the listed names must work directly in generation requests.

## Subtasks
- [x] 1. `GET /v1/models` → the SQLite registry
      Registered the existing `appModels` handler on `GET /v1/models`
      (previously the path fell through to the engine proxy and showed only
      what the engine served). `/models` keeps working as before.
- [x] 2. One response that answers both dialects
      Items now carry OpenAI's fields (`object`, `created`, `owned_by`)
      plus Anthropic's (`type`, `display_name`, `created_at` ISO-8601),
      plus the app's (`served`, `family`, `quant`, `format`). Each client
      ignores the other's fields.
- [x] 3. Bare id → engine name in generation
      The engine serves the app's models as `local/<registry id>` while the
      list advertises the bare id: `applyProfile` (the generation-path body
      pass) now rewrites a bare `model` to `local/<id>` (already-local ids
      pass through). The rewrite runs even without a profile; a body with
      nothing to change still passes through byte-identical. Logged as
      `model <id> → local/<id>`.

## Verification
- `TestAppModelsBothEndpoints` (both paths, both dialect fields, registry
  content), `TestModelRewriteToEngineName` (bare rewritten, local
  untouched), existing profile tests adapted (pass-through case now uses a
  local id).
- E2E: `GET /v1/models` returns the registry (2 gemma models) instead of
  the engine's view; `POST /v1/chat/completions` with the listed bare id →
  relay log shows the rewrite, engine receives `local/<id>`. Full suite
  green.
