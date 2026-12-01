# Task: Add the mlx-serve engine to the app configuration

## Goal
Settings → Engine gains a dedicated **MLX-serve** section and the app can run
the `mlx-serve` native engine (the one documented in `docs/mlx-serve.md` and
selectable per model) as an alternative to the managed Splash runtime.

## Subtasks
- [x] 1. Engine kinds + launch plans (`app/splash/engine_kind.go`,
      `app/splash/engine_launch.go`)
      Introduce `EngineKind` (`splash`, `mlx-serve`) with label/valid/from-string
      helpers; an `EngineLaunch` plan (bin, args, env) resolved per kind — splash
      keeps going through the runtime launcher + `buildServeArgs`, mlx-serve runs
      the native binary (`serve --model-dir … --port …` + `DYLD_LIBRARY_PATH=…/lib`).
- [x] 2. Engine store keys and API surface
      `store`: per-model override key `engine`, general setting `engine_kind`
      (default `splash`); `app/splash/client.go`: `EngineInfo.kind`, `Engines`,
      `SetEngine`, `DefaultEngine`, `GetEngineOverride`, `SetEngineOverride`,
      kind-aware `ReadEngineInfo`.
- [x] 3. Process manager: resolve the engine per load (per-model override wins
      over the general default) and run the mlx-serve plan.
- [x] 4. Engine manager: mlx-serve install source (version dir, current
      symlink, web install, archive install, remove) under
      `~/splashmanager/engines/mlx-serve/`.
- [x] 5. Frontend: Settings → Engine MLX-serve section + engine selector;
      per-model engine select in the model detail modal.
- [x] 6. Regenerate mygo bindings, typecheck, Go build + tests.
- [x] 7. Docs + task bookkeeping (this file → `docs/task/complete/`).
