# Fix: Thinking badge displaced the live progress bar

## Goal
The `thinking: <level>` badge added as a sibling grid item in the
Dashboard live rows took the progress bar's grid cell (the extra
`.badge` also matched the span-2 row rule), moving the bar.
Restore the original layout: phase + thinking badges travel as one
grid item (`.live-badges` flex wrapper), so the bar and stats keep
their column/row with or without thinking shown, on every engine's
live row (Splash, llama.cpp, mlx-serve).

## Subtasks
- [x] 1. Wrap phase + thinking badges in one grid item
      dashboard.ts rows + `.live-badges` CSS in style.css.
- [x] 2. Verify
      TypeScript typecheck and web build pass.
