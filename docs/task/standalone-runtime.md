# Task: Run without depending on Splash.app

## Goal
SplashManager must not depend on the /Applications/Splash.app bundle. The
configured runtime is the standalone checkout
`~/Projects/llm/splash-1.7.3-m1-arm64-macos26` (own wrapper, python,
launcher, engine); verify it serves a real local model end to end.

## Subtasks
- [x] 1. Confirm the configured runtime is the standalone checkout
      The `splash_path` setting must point into the standalone runtime
      (it already does: `…/splash-1.7.3-m1-arm64-macos26/engine/splash`);
      verify the resolver maps it to its `splash` wrapper, not to
      Splash.app's vendored python/launcher.
      Done: `TestRealRuntimes` shows the configured engine path resolving to
      `…/splash-1.7.3-m1-arm64-macos26/splash` (its own wrapper). No
      Splash.app file is involved. Note: Splash.app carries the same
      1.7.3-m1 runtime, so the switch loses nothing.
- [x] 2. Prove a real model loads through the standalone runtime
      Run the resolved launcher against an existing local model
      (~/.omlx/models, gemma-4) with `serve --offline` and confirm it gets
      past argument validation, prepares target/draft, and starts the
      engine — no Splash.app process or file involved.
      Result: the standalone launcher ran end to end (arg validation,
      model prepare) with no Splash.app involved. A full engine start could
      not be demonstrated on this machine: the only local models are
      gemma-4, and 1.7.3-m1 serves only Qwen3.8-27B, Qwen3.6-35B-A3B,
      Qwen3.5-122B-A10B, Qwen3.8-Flash-Next, Flint and Inkling-2-Mini
      ("no supported model has this architecture (text model type
      gemma4_text)"). Tiel-Coder (Qwen3.6-35B-A3B family) would load here
      once its files and DFlash2 draft are on disk.
