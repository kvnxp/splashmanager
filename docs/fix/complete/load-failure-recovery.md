# Fix: load failures must never block subsequent loads or unloads

## Goal
Make model lifecycle recovery atomic and deterministic after HTTP load errors,
engine crashes, cancellation, and fallback exhaustion. A failed attempt must
leave Load/Unload usable and must never be mistaken for a later intentional
unload or load.

## Subtasks
- [x] 1. Serialize public LoadModel/UnloadModel operations and clear stale
      process error/progress state during intentional stop or unload.
- [x] 2. Keep mlx-serve load-by-path failures attached to the failed attempt,
      while avoiding stale failure modals after cancellation or a later load.
- [x] 3. Make exhausted fallback states set a clear final failed status/error
      and keep the UI watcher responsive to superseded, stopped, failed, and
      ready loads.
- [x] 4. Add focused Go/TypeScript verification for cancellation, stale error
      clearing, retry, and switching models after failure.
