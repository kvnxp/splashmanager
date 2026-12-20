# Task: Two-column card row in model General tab

## Goal
The model modal's General tab stacks three full-width cards — Engine,
Profile, Draft — each with a long description, then the General field
grid. Reclaim vertical space: lay Engine and Draft side by side in two
columns and keep Profile full-width below them, so the field grid starts
higher. The modal sheet is 92rem wide (max-block-size 94vh, scrolls), so
two ~half-width cards have room; below 56rem the row collapses to one
column. Field grids and other tabs are untouched.

Chosen layout (user-confirmed): `Engine | Draft` on top,
`Profile` full-width below, then the General detail-grid.

## Subtasks
- [x] 1. models.ts generalHead: wrap the Engine card and the Draft card
      in a two-column row container; move Profile below the row as a
      full-width card (keep its h3 heading or fold into the card title —
      match Engine/Draft which carry no h3). Preserve all control
      wiring (engine.input, draftSelect, browse/clear, profile editor).
      Files: app/src/views/models.ts.
      Result: `.general-cards` wraps Engine + Draft (Draft h3 dropped,
      its card already carries the "Draft model" title); Profile h3 +
      card follow full-width below the row. Wiring unchanged.
- [x] 2. style.css: `.modal-col .general-cards` grid
      (two equal columns, gap 0.75rem) with a max-width 56rem fallback to
      one column; cards inside the grid keep their internal stacked
      setting-row layout (descriptions wrap in half width).
      Files: app/src/style.css.
- [x] 3. Verify: `bun run typecheck`, `bun run build:web`; check off;
      move this file to docs/task/complete/; commit + push.
      Result: both pass.
