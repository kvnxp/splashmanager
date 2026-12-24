# Fix: Thinking level as a badge next to the seconds

## Goal
Render the reasoning level as a Badge pill (`thinking: high`)
inside the live-row stats line, right after the elapsed seconds,
instead of plain text — only when the request reasons. The badge
lives inside the stats span (not a grid item), so the row layout
(phase badge / progress bar / stats) is untouched on Splash,
llama.cpp and mlx-serve rows.

## Subtasks
- [x] 1. Render thinkingBadge inside the stats span
      dashboard.ts rows + `.live-stats > .badge` spacing in
      style.css.
- [x] 2. Verify
      TypeScript typecheck and web build pass.
