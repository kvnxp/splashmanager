# Task: Model settings tabs

## Goal
Organize the per-model settings modal (`app/src/views/models.ts`, `detailModal`) so serve parameters are browsable by category instead of one long grid: a tab bar (General / Memory / Performance / Cache / Speculative / ANE / Advanced) with one detail-grid panel per category. Engine gating, auto-save and the restart flow keep working unchanged; tabs left with no visible row are hidden, and a dirty field raises its "!" flag on its tab.

## Subtasks
- [x] 1. Tab bar and category panels in the model detail modal
      In `app/src/views/models.ts` `detailModal`: replaced the single "Serve options" `detail-grid` (colB) with a `.tabs` segmented bar plus one `.detail-grid` panel per category (General / Memory / Performance / Cache / Speculative / ANE / Advanced, 63 fields total), reusing the existing `.tab`/`.tab-active` styles and the settings.ts Engine-section tab pattern. Every `data-field` attribute is kept so `updateVisibility` gating is unchanged. Panels toggle via inline `style.display` because `.detail-grid { display: grid }` beats the UA `[hidden]` rule.
- [x] 2. Tab state: visibility, dirty flags, empty tabs
      `refreshTabs()` hides tabs whose rows are all gated away by the engine (active tab falls back to the first visible one) and calls `paintTabs()`; it is invoked at the end of `updateVisibility`, so it runs on modal open and after every engine/visibility change. A dirty field raises the "!" restart flag on its tab via `paintTabDirty`, wired into `renderDirty`. Fix applied for the blank-tabs bug: `refreshTabs()` was initially never called, leaving panels `display:none` and engine-gated tabs empty — now called from `updateVisibility` (models.ts:1620).
- [x] 3. Move the Type (model_type) row from the Engine card into the Advanced panel
      `model_type` moved out of the Engine card (colA) into the Advanced panel as a `detail-grid` row, keeping its `data-field` gating (`show("model_type", mlx)`).
- [x] 4. Verify
      `npm run typecheck` in `app/` passes (no Go changes). Task moved to `./docs/task/complete/`.