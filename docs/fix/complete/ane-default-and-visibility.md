# Fix: ANE defaults and live visibility

## Goal
Make ANE configuration unambiguous and visible. Splash default means ANE
enabled unless `ane=off`; mlx-serve default means leave ANE engine flags
unset; dashboard shows live ANE gauges when mlx-serve reports them.

## Subtasks
- [x] 1. UI: rename Splash default to "On · Default" and explain that default
      preserves engine behavior; mlx-serve fields keep "Engine default".
- [x] 2. mlx-serve: only send `--ane`/`--ane-prefill`/`--ane-*` for explicit
      per-model choices; never infer an unsupported family.
- [x] 3. Splash: `ane=on` may omit `--disable-ane`; `ane=off` adds it.
      Recalibration/share/minimum retain their existing explicit mappings.
- [x] 4. Metrics: parse `ane_int8_bytes` and `ane_layers` from mlx-serve
      `/metrics.json`; add Memory or System dashboard cards.
- [x] 5. Verification: live load on Qwen3.5/Qwen4 if supported, and one
      unsupported model; confirm macOS monitor/logs/metrics behavior.
- [x] 6. Tests/docs/build and move fix to complete.
