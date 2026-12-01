# Task: mlx-serve model loading (MLX + GGUF)

## Goal
The app launches mlx-serve but no model ever loads: `--model-dir <model>` is
the wrong shape (mlx-serve discovers model dirs as SIBLINGS of a --model-dir
parent, so a model dir discovers 0), the server stays headless, the relay
rewrites `model` to Splash's `local/<id>` namespace which mlx-serve does not
know, and a load never reaches ready. Verified against the live engine:
`/v1/load-model {"model": "<dir>"}` loads a model by path (MLX and GGUF,
GGUF routed by `--engine auto` to ds4/llama.cpp), the engine-side id is the
dir basename, and the POST blocks until the load completes.

## Subtasks
- [x] 1. Headless launch: mlx-serve argv drops the useless `--model-dir`,
      binds `--host 127.0.0.1` (engine defaults to 0.0.0.0 — LAN)
      (`app/splash/engine_launch.go` + tests).
- [x] 2. Load by path: after the server listens, POST `/v1/load-model`
      `{"model": <dir>}` (long timeout), record the engine-side id (dir
      basename), flip ready; a failed load stops the server and hands the
      load to the next engine in the fallback chain
      (`app/splash/process.go`, client method).
- [x] 3. Relay id mapping: generation requests rewrite `model` to the
      engine-side id on mlx-serve (Splash keeps `local/<id>`)
      (`app/apiserver/server.go` + wiring in `app/main.go`).
- [x] 4. Tests: argv, engine-id mapping, relay rewrite; verify (build,
      tests, tsc) + docs row + task file → `docs/task/complete/`.
