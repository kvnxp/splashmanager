# Fix: Thinking level next to the elapsed seconds

## Goal
Move the reasoning level from a badge next to the phase badge to
the end of the live-row stats, right after the elapsed seconds
(`… · 12.3 s · thinking: high`), only when the request reasons.
This restores the original live-row structure exactly (phase
badge, progress bar, stats) — no extra grid item — on Splash,
llama.cpp and mlx-serve rows. Supersedes the `.live-badges`
wrapper from thinking-badge-layout.

## Subtasks
- [x] 1. Render thinking in stats after the seconds
      requestRow stats array + llama/mlx row stats; drop the
      badge helper and the `.live-badges` CSS.
- [x] 2. Verify
      TypeScript typecheck and web build pass.
