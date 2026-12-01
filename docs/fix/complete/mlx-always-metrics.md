# Fix: mlx-serve always launches with --metrics

## Goal
mlx-serve runs with Prometheus metrics on: GET /metrics, /metrics.json and
the panel on the index page (docs/mlx-serve.md).

## Subtasks
- [x] 1. Add `--metrics` to the mlx-serve serve argv
      (`app/splash/engine_launch.go`) + launch test.
- [x] 2. Verify (build, tests) and move the fix file to
      `docs/fix/complete/`.
