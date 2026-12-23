# Task: Glimmer affine preflight before the Splash engine launch

## Goal
Fail fast with a clear SplashManager message instead of the engine's cryptic prepare errors when a Muse Glimmer MLX affine repack (e.g. seudonym's QAD target + QAT DFlash2 draft, made for oMLX) is loaded with the Splash engine, which only loads Meta `fractional_q4` Glimmer checkpoints: a non-`fractional_q4` draft against a quantized Glimmer target is rejected before launch (the chain skips Splash with the reason recorded), and a non-`fractional_q4` Glimmer target without an incompatible draft logs a text-only/vision-skipped warning and still loads. Small change → placeholder `1.2.0` → `1.3.0`.

## Subtasks
- [x] 1. Preflight helper (`app/splash/glimmer_preflight.go`)
      `glimmerPreflight(modelPath, draftPath)` reads both `config.json` files (model_type + quantization mode from `quantization`/`quantization_config`): non-Glimmer or unquantized targets pass; Glimmer + quantized target + known non-`fractional_q4` draft → fatal message naming both modes and the alternatives (drop the draft for text-only, use Meta's fractional_q4 pair, or oMLX); Glimmer + non-`fractional_q4` target otherwise → warning (text-only, vision tower skipped).
- [x] 2. Wire into the Splash launch (`app/splash/engine_launch.go`, `app/splash/process.go`)
      The Splash branch of `launchEngine` resolves the draft exactly like `buildServeArgs` (override, exists, not DSpark), runs the preflight, returns the fatal as an error and the warning on a new `EngineLaunch.Warnings` field; `startChain` logs warnings before launching the plan.
- [x] 3. Tests (`app/splash/glimmer_preflight_test.go`)
      Table tests over temp config dirs: non-Glimmer, fractional pair, affine pair (fatal), fractional target + affine draft (fatal), affine target without draft (warning only), affine target + fractional draft (warning only), missing/unreadable configs (pass).
- [x] 4. Bump the version
      Placeholder `1.2.0` → `1.3.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 5. Verify and close the task
      `go vet` + targeted Go tests (new + engine launch suites), move this file to `docs/task/complete/`, commit and push to `dev`.
