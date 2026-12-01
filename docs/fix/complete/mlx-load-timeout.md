# Fix: the model-load POST must not inherit the 3 s poll timeout

## Goal
`LoadModelByPath` ran on the shared SplashClient whose http.Client has a
3 s Timeout (sized for health/status polls). The GGUF load was killed ~3 s
in — mid `llama.cpp opening engine` — then the false failure stopped the
server. The load must run on its own client with the context carrying the
15 min budget, and engine errors must surface their message.

## Subtasks
- [x] 1. `LoadModelByPath` uses a dedicated client (no global timeout),
      reports the engine's error message on non-200.
- [x] 2. Verify (build, tests) and move the fix file to
      `docs/fix/complete/`.
