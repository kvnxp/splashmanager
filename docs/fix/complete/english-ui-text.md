# Fix: Spanish text in the app UI

## Goal
Several user-visible strings and code comments were in Spanish. Per the
project rules (all code and documentation in English), translate them.

## Subtasks
- [x] 1. `app/src/views/benchmark.ts`: "Iniciar test" → "Start test",
      "Última prueba realizada" → "Last test run", "Historial" →
      "History" (button + modal), comments updated.
- [x] 2. `app/src/views/models.ts`: "Sí" → "Yes", "Calculando estimación
      de memoria…" → "Estimating memory…", "Estimación no disponible:
      faltan datos de arquitectura" → "Estimate unavailable: missing
      architecture data".
- [x] 3. `app/src/app.ts`: engine-update notice cards ("Actualización de
      X disponible" → "Update available for X", "Descartar" → "Dismiss",
      "Instalar ahora" → "Install now", "Actual … → …" → "Current … →
      …", aria-label "Cerrar" → "Close"), install toast, and the Spanish
      comments in the update-notification block.
- [x] 4. Verify: `bun run typecheck`, `bun run build:web`, rebuild the
      app bundle, restart it, and confirm the served bundle contains the
      English strings and no Spanish remains.
- [x] 5. Move this file to `docs/fix/complete/`.