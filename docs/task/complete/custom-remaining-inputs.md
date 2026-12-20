# Task: Value+unit Custom for remaining large-count inputs

## Goal
Continue the value+unit Custom pattern (custom-size-input,
custom-count-input) to the remaining inputs that still demand raw large
numbers, so every Custom in Settings and the model modal is typed in
human units:

- Settings choice Custom still free-text: max_image_patches (pixels,
  e.g. 8388608 — presets are already labelled 8/16/32 MP).
- Settings mlx-serve text inputs: max_resident_mem and prefix_cache_disk
  are free-text sizes ("24GB", "4G") where value+unit avoids typos and
  the 0/auto sentinel dance; their sentinel semantics (empty = default/
  auto, 0 = disabled) must be preserved. os_reserve_gib, wired_margin_gib
  and shutdown_persist_secs/timeout are small counts with placeholders —
  keep as-is (document why).
- Model-modal plain counts stay free text by design (human-scale values).
- Settings durations: none currently suffixed; idle_release lives in the
  model modal (already s/m/h). No Settings duration conversion needed.

Stored values never change format: pixels exact, mlx-serve sizes keep
the engine form the launcher already emits (suffixed or 0/auto).

## Subtasks
- [x] 1. Pixel counts: format.ts pixel units (""/K/M with K=1024,
      M=1048576 — binary, matching the MP presets 8388608=8M) with
      parse/format helpers; wire max_image_patches Custom in Settings
      rowControl (new RowSpec.pixels mode, stored exact).
      Files: app/src/format.ts, app/src/views/settings.ts.
- [x] 2. mlx-serve size text inputs: max_resident_mem and
      prefix_cache_disk become value+unit (B/K/M/G/T) with sentinel
      handling in the save path: empty amount = default (key removed),
      explicit 0 = "0" (disabled) only when the amount box is 0 with
      unit B... define: amount "" → key omitted; amount "0" → "0";
      otherwise suffixed form. Keep the placeholder hints.
      Files: app/src/views/settings.ts (mlx options card).
      Result: sizeSentinelInput wraps sizeInput; a stored "auto" reads
      as empty (default), "0" disables, else suffixed ("24G").
- [x] 3. Verify: typecheck + web build; round-trip checks (8 M →
      8388608; stored 4194304 opens as 4 M); check off; move this file
      to docs/task/complete/.
      Result: both pass; all MP presets round-trip (4/8/16/32 M).
