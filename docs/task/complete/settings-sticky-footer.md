# Task: Sticky Save footer in Settings sections

## Goal
Settings sections put their Save button at the end of the scroll
(General: Restore defaults + Save after four cards; API: Apply/Save as
the last card row), so saving at the top of a long section means
scrolling to the bottom first. Pin the save actions in a sticky footer
at the bottom of the scroll container — always visible while the
content scrolls — mirroring the model modal's existing sticky Save
footer pattern (position:sticky; bottom:-1rem; hairline top border;
card background). Scope (user-confirmed): Settings complete —
General (Save + Restore defaults) and API (Save). The model modal
already has this pattern; small short modals (profile editor, keys,
save slot) stay as-is.

## Subtasks
- [x] 1. style.css: add a shared `.settings-foot` class (sticky bottom,
      flex end-aligned, hairline top border, card background, padding)
      so both sections use one definition instead of inline styles.
      Files: app/src/style.css.
- [x] 2. settings.ts generalSection: move Restore defaults + Save out
      of the trailing row into a `.settings-foot` bar appended to the
      section (sticky within the .content scroll container); keep the
      restore re-render behavior (querySelector(".settings-section")).
      Files: app/src/views/settings.ts.
- [x] 3. settings.ts apiSection: remove the inline Apply/Save row from
      the access card and put its Save button in the same sticky footer
      (apply handler unchanged: key + disabled + port).
      Files: app/src/views/settings.ts.
- [x] 4. Verify: `bun run typecheck`, `bun run build:web`; check off;
      move this file to docs/task/complete/; commit + push.
      Result: both pass.
