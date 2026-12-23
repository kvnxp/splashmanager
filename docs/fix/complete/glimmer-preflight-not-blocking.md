# Fix: Glimmer preflight must not block the engine load attempt

## Goal
The Glimmer affine preflight added in `glimmer-affine-preflight` currently rejects the launch before the Splash engine runs ("no usable engine … Splash engine cannot load this Glimmer pair"). The user reports this is wrong UX: SplashManager must never block the engine from trying to load a model. Remove the fatal rejection — the preflight becomes warning-only (logged before launch), so the engine always gets its attempt and its own prepare result decides. Small fix → placeholder `1.5.0` → `1.6.0`.

## Subtasks
- [x] 1. Make the preflight warning-only (`app/splash/glimmer_preflight.go`)
      `glimmerPreflight` returns a single warning string: an incompatible draft yields a "may be rejected in prepare … attempting the load anyway" warning, an affine target without an incompatible draft keeps the text-only/vision warning. No fatal path remains.
- [x] 2. Launch wiring (`app/splash/engine_launch.go`)
      Drop the fatal error branch; any preflight warning rides on `EngineLaunch.Warnings` and is logged by `startChain` as today. The draft flag/argv is untouched.
- [x] 3. Tests (`app/splash/glimmer_preflight_test.go`)
      Table cases now expect warnings (never a rejection): affine pair and fractional-target+affine-draft warn with `fractional_q4` guidance; integration test proves the affine pair still resolves a launch plan carrying `--draft-model` plus the warning.
- [x] 4. Bump the version
      Placeholder `1.5.0` → `1.6.0` (tenths rule) in `app/mygo.config.ts` + `README.md`.
- [x] 5. Verify and close the fix
      `go vet` + targeted Go tests, move this file to `docs/fix/complete/`, commit and push to `dev`.
