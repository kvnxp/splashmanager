# Task: DSpark drafts alongside DFlash in model settings

## Goal
Let a model use a DSpark draft as well as a DFlash draft. Today the draft
picker only finds names matching `dflash2|draft`, so a DSpark GGUF
(`MiniCPM5-15B-A2.5B-DSpark-GGUF`) is never offered. In llama.cpp, a draft
whose name lacks `dflash` falls back to `--spec-type draft-simple` instead
of `draft-dspark`. The user must be able to filter DSpark drafts and pick
one in the model configuration, like DFlash.

## Findings
- `app/splash/engine_launch.go:316-330`: the spec type is inferred from the
  draft path (`dflash2` → dflash2, `dflash` → dflash, otherwise `draft`).
  No `dspark` case, so a DSpark draft becomes `draft-simple`.
- `app/src/views/models.ts:618`: the draft candidate list is
  `/dflash2|draft/i`. A DSpark path matches neither unless the folder name
  contains "draft".
- `app/src/views/models.ts:775`: the llama.cpp "Speculative decoding" select
  already offers DSpark (`llama_spec_type = dspark`), but it is only honored
  when no draft is set; the draft path overrides it.
- `app/splash/engine_launch.go:541-543`: the draft ranking knows dflash2,
  dflash and draft only.
- mlx-serve v26.12.2 contains DSpark internals (`DSPARK_*` env/cache
  symbols) but no documented `--drafter` type flag. Whether it accepts a
  DSpark drafter is not verified: test with a real load before claiming it.
- Splash: no DSpark support found in `launcher.py`.

## Use cases
1. llama.cpp + DSpark GGUF draft: appears in the picker, runs with
   `--spec-type draft-dspark`.
2. llama.cpp + DFlash2 / DFlash draft: unchanged.
3. llama.cpp + no draft: unchanged.
4. Draft picker filter: All / DFlash2 / DFlash / DSpark / Other, applied to
   the scanned drafts.
5. Explicit "Speculative decoding" choice (DSpark) with a draft that has no
   type in its name: the explicit choice wins over the name inference.
6. mlx-serve + DSpark draft: passed as `--drafter` only once verified;
   otherwise the picker shows a "not supported by this engine" note.
7. Splash + DSpark draft: unsupported today; the picker warns instead of
   loading a draft the engine ignores.
8. Missing draft file: already skipped with a confirmation (previous fix).

## Subtasks
- [x] 1. Go: add `draftKind(path) string` (dflash2 | dflash | dspark |
      draft) in `app/splash/engine_launch.go`; map dspark to
      `--spec-type draft-dspark`; explicit `llama_spec_type` wins when set.
      Update `resolveLlamaDraft` ranking to include dspark.
- [x] 2. Go test: a DSpark GGUF yields `--spec-type draft-dspark`; a DFlash2
      draft is unchanged; an explicit spec type overrides the name.
- [x] 3. UI: draft candidates include DSpark (`dspark` in the name) and
      generic drafts; `isDraft` in `app/src/views/models.ts` recognizes
      DSpark too.
- [x] 4. UI: draft picker filter chips (All / DFlash2 / DFlash / DSpark /
      Other); the section title becomes "Draft" instead of "Draft (DFlash2)".
- [x] 5. UI: per-engine note for DSpark on mlx-serve and Splash (see use
      cases 6-7); no silent load of an unsupported draft.
- [x] 6. mlx-serve DSpark drafter: no DSpark-capable mlx-serve model is
      available here, so support is not verified. Decision: DSpark drafts
      are excluded from mlx-serve (`launchMLXServe`), covered by
      `TestMLXServeSkipsDSparkDraft`. Revisit when a DSpark-capable build
      and a model are available.
      record the result here before enabling it.
- [x] 7. Docs: `docs/architecture.md` engine_launch row (draft kinds).
      `docs/model-parameters.md` is the upstream Splash reference: not changed.
- [x] 8. Verify: `go test ./...`, `bun run typecheck`, `bun run build:web`.
- [x] 9. Move this file to `docs/task/complete/`.
