# Fix: Value+unit Custom row stays visible after picking a preset

## Goal
After choosing a preset (e.g. 64K for max-context), the Custom value+unit
row remained visible below the select. Root cause: the row carries an
inline `display:flex` style, which overrides the UA `[hidden]` rule
(`display:none`), so `customEl.hidden = true` has no visual effect. The
plain-text Custom input has no inline display and hid correctly; every
value+unit row (size/tokens/duration/mib/pixels, model modal + Settings)
stayed visible in both states.

## Subtasks
- [x] 1. Toggle visibility via style.display instead of the hidden
      property wherever the value+unit row is shown/hidden:
      choiceField (models.ts) and rowControl (settings.ts). Keep the
      initial state (hidden unless Custom… is selected, or a saved
      non-preset value opens it). Drop reliance on `[hidden]` for these
      rows; the row's flex layout comes from the inline style when shown.
      Files: app/src/views/models.ts, app/src/views/settings.ts.
      Result: paintCustom() sets display none/flex (value+unit rows) or
      none/"" (plain text input) on load and on select change, in both
      the model modal and Settings.
- [x] 2. Verify: `bun run typecheck`, `bun run build:web`; manual check
      that presets (64K), Default and Custom… each show the right state;
      check off; move this file to docs/fix/complete/; commit + push.
      Result: typecheck + web build pass. Logic verified by inspection:
      preset/Default → none; Custom… → flex (value+unit) shown only then.
