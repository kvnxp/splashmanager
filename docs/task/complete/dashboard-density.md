# Task: Dashboard density — use the blank space

## Goal
Reorganize the Dashboard layout so panels and cards fill the
available width instead of leaving empty tracks: sparse sections
(Cache with 1 card, Requests with 2) currently reserve ghost
grid columns, the body is fixed at 2 multicol columns, and the
Accounts table / llama.cpp progress bar sit in one narrow track.

## Subtasks
- [x] 1. CSS density rework (`app/src/style.css`)
      `.metric-grid`: `auto-fill` → `auto-fit` with
      `minmax(min(8.75rem, 100%), 1fr)` so unused tracks collapse
      and filled tracks stretch (also benefits the Benchmark
      metric boxes). `.dashboard-body`: responsive multicol via
      a container on the dashboard view (2 columns ≥ 52rem,
      3 ≥ 84rem, viewport media query as fallback), uniform
      0.75rem gaps. `.metric-grid > .span-all` spans all tracks;
      metric cards get `min-width: 0`.
- [x] 2. Wire `span-all` and the container in `dashboard.ts`
      `TableCard` (Accounts) and the llama.cpp prefill progress
      bar span all columns; the view root gets the
      `dashboard-view` container class.
- [x] 3. Verify and push
      `bun run typecheck`, `bun run build:web`; commit and push
      `dev` (no Actions on dev pushes by design).
