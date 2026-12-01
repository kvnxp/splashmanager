# Fix: fallback only in auto mode — pinned engines do not fall back

## Goal
The engine fallback chain must run only when no per-model engine is pinned
(no `engine` override → general default first, then the rest). An explicit
per-model engine choice (splash | mlx-serve) runs that engine alone — its
failure is the load's error, not a reason to switch engines.

## Subtasks
- [x] 1. `LoadModel`: build the chain from the override — no `engine`
      override → `EngineChain(default)`; pinned override → single-engine
      chain (`app/splash/process.go`).
- [x] 2. Model modal: Engine default label "Auto · Default" + description
      clarifying auto = full chain, pinned = no fallback
      (`app/src/views/models.ts`).
- [x] 3. Test: pinned engine that fails does not fall back.
- [x] 4. Verify (build, tests, tsc) and move the fix file to
      `docs/fix/complete/`.
