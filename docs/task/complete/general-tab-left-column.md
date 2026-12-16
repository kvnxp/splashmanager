# Task: General tab left column

## Goal
Collapse the model detail modal to a single tabbed column: move the former left column content (identity metadata + capability badges, Engine card, Profile card, Draft card) to the top of the General tab panel, above the General field grid, and drop the two-column `modal-cols` layout.

## Subtasks
- [x] 1. Move left column into the General tab
      In `app/src/views/models.ts` `detailModal`: the `colA` construction became a `generalHead: HTMLElement[]` list (identity row with caps badges + Finder/page buttons, Engine card, Profile h3 + card, Draft h3 + card); `addTab` now wraps its rows in an inner `.detail-grid` inside a plain wrapper panel and returns the panel; `generalPanel.prepend(...generalHead)` stacks the former left column above the General field grid; the body is `h("div", { class: "modal-col" }, tabBar, panelsBox)` — a single tabbed column (the now-inaccurate "Serve options" h3 was dropped, matching the settings.ts convention of no heading above tabs). `.modal-col` descendant styles keep setting-row stacking and detail-grid sizing. Dead `.modal-cols` CSS rule and its narrow-window media query removed from `app/src/style.css`.
- [x] 2. Verify
      `npm run typecheck` in `app/` passes (no Go changes). No remaining `colA`/`colB`/`modal-cols` references. Task moved to `./docs/task/complete/`.