# Task: Model list — format badges, filter and search

## Goal
In the Models view, each row shows a badge with the model kind (MLX, GGUF
or DFlash2 draft), and the list can be filtered by kind and searched by
text — so a mixed folder is scannable at a glance.

## Subtasks
- [x] 1. Format badge per row
      In `app/src/views/models.ts`: `formatBadge(m)` — "DRAFT" when the
      id/path matches the DFlash2 draft pattern (same
      `/dflash2|draft/i` the detail modal uses for draft candidates),
      else "MLX" / "GGUF" from the registry `format`. The format text
      drops from the subline (the badge covers it): family · quant remain.
- [x] 2. Filter chips + search box
      A toolbar row above the list: a search input (matches id, family and
      quant) and segmented filter chips All / MLX / GGUF / DRAFT reusing
      the `.tabs`/`.tab` styles from the Download view. DRAFT is its own
      category: MLX/GGUF chips exclude drafts. An empty result under a
      filter/search shows a distinct placeholder. Filter/search state
      survives live state re-renders.
- [x] 3. Verify
      `bun run typecheck` + `bun run build:web` green; `bun run dev` shows
      the badge on each row, the filter narrows the list, and the search
      box narrows it further.
