# Task: dashboard unified panels

## Goal
The top of the dashboard (model banner + request/load progress bars)
stays as is. Everything below it felt scattered: six full-width
sections trailing empty grid columns with lots of unused space.
Restyle the metric sections into the "omlxStatus" look — one bordered
panel per section (icon + title + a summary on the right, inset stat
cells inside) tiled two per row on wide windows — so the area reads
as a unified grid that fills the width.

## Subtasks
- [x] 1. Panel restyle
      `app/src/views/dashboard.ts`: `Section()` takes a panel icon and
      an optional header-right element; per-panel 16x16 stroke icons
      (bolt, list, hex, diamond, chip, monitor) in the sidebar icon
      style. Header summaries: Performance → decode tok/s, Requests →
      "N active", KV cache → hit-rate badge, Memory → memory-pressure
      badge, System → "up <uptime>".
      `app/src/style.css`: `.metric-section` becomes a bordered card
      panel; inner `.card`s become inset cells (fill-soft background,
      no border/shadow, tighter padding); `.section-title` becomes a
      normal-case flex header with the icon.
- [x] 2. Two-column tiling
      `app/src/style.css`: on viewports ≥ 71rem the sections flow
      `columns: 2` (balanced, `break-inside: avoid`) so panels tile
      side by side; below that they stack single-column as before.
- [x] 3. Compact density (no-scroll target)
      `app/src/style.css`: stat-cell grid widens to
      `repeat(auto-fill, minmax(7.5rem, 1fr))` (3–4 cells per panel
      instead of 2); `.card` value drops to 14pt, cell padding to
      0.375rem 0.5rem with `line-height: 1.25`; panel padding to
      0.625rem 0.75rem, panel gap and section-title gap to 0.75rem /
      0.375rem; `.view-header` bottom margin and `.dashboard-body`
      top margin tightened; `.content` top padding to 1rem. Result:
      at 1440×900 and 1600×950 the whole dashboard (banner + six
      panels) fits in one screen; at 1280×800 it overflows by less
      than one panel row.
- [x] 4. Merge KV cache + Memory
      `app/src/views/dashboard.ts`: the standalone "KV cache" panel is
      folded into "Memory" (renamed "Memory & KV") and the merged panel
      is ordered directly below Performance. Cells: Metal, KV pages,
      new "KV on disk" (`kv.window.slim_bytes`, slim-pages spilled to
      SSD), Window, Hit rate, Accounts table. The now-unused `hex`
      panel icon is dropped; the header keeps the memory-pressure
      badge.

## Verification
- Headless-Chrome screenshots of a preview harness (real dashboard.ts
  + style.css + status_v8.json data): 1280 (2 columns), 900 (single
  column), 1600, and forced dark mode — panels, badges and inset
  cells render correctly in all.
- Scroll fit measured via the harness (`.content` scrollHeight vs
  clientHeight): after the merge, 1440×900 and 1600×950 fit with
  room to spare, 1280×800 overflows by ~40px.
- `tsc --noEmit` and `bun run build:web` pass (dist + apiserver/ui
  regenerated with the merged layout).
