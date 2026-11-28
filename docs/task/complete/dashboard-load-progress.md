# Task: dashboard shows the loading model + progress

## Goal
While a model is loading, the Dashboard banner shows the model being
loaded and its load progress bar (same data the Models view uses),
instead of a blank "waiting for /status…" banner.

## Subtasks
- [x] 1. Banner load state
      `app/src/views/dashboard.ts`: when `state.procStatus ===
      "starting"` + `procModel`, the banner shows that model and a row
      with the load progress bar (stage label + % from
      `state.loadProgress`, indeterminate when unknown). `stageLabel`
      moved to format.ts (shared with models.ts).

## Verification
- Build + typecheck; E2E mock: during the load window the state carries
  procModel + loadProgress (same data proven in the models E2E).
