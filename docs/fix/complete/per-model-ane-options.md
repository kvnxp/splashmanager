# Fix: per-model ANE options for Splash and mlx-serve

## Goal
Move ANE configuration from machine-wide General settings into each model.
Keep Splash and mlx-serve ANE controls engine-specific and only pass valid
flags for the selected engine.

## Subtasks
- [x] 1. Remove `ane` from the General launch options UI and stop relying on
      machine-wide ANE state for model estimates and launches.
- [x] 2. Add Splash per-model fields:
      `ANE (on/off)`, `recalibrate ANE`, `ANE FFN share`, and
      `ANE FFN minimum rows`.
- [x] 3. Add mlx-serve per-model fields:
      `ANE (on/off)`, `ANE prefill`, `ANE slots`, `ANE image`,
      `ANE video`, and `ANE audio`.
- [x] 4. Map fields in `launchMLXServe` and `buildServeArgs`:
      Splash `ane → on/off`; `recalibrate_ane`, `ane_ffn_share`,
      `ane_ffn_minimum_rows`; mlx-serve `ane`/`ane_prefill`/`ane_slots`/
      `ane_image`/`ane_video`/`ane_audio`.
- [x] 5. Hide and validate fields by engine/format; no llama.cpp ANE flags.
- [x] 6. Add launcher tests for Splash and mlx-serve ANE argv, and
      safetensors/GGUF visibility expectations.
- [x] 7. Run Go tests, typecheck/build, and move this fix to complete.
