# Fix: choice-field custom controls in one row (3 columns)

## Goal
Reported: in model settings, the preset select takes a full row and
the custom amount + unit stack below it (the scaled-input row even
reuses the column class, so amount and unit stack too). Requested
layout: 3 columns on one line — [preset select] [custom amount]
[unit] — with the custom columns activating only when "Custom…" is
chosen. Apply to every parameter built on `choiceField` (tokens,
sizes, durations, MiB, and plain custom text).

## Subtasks
- [x] 1. CSS: `.choice-row` flex row (select and custom share the
      line; scaled row gets its own `.scaled-row` flex class);
      retire the column `.choice-field` rules; `.choice-custom-off`
      dims inactive custom controls.
- [x] 2. `scaledInput`: row uses `.scaled-row` (no inline
      margin/display) — standalone usages (settings pixel input)
      also become horizontal.
- [x] 3. `choiceField`: container becomes `.choice-row`;
      `paintCustom` toggles disabled (not display) on the custom
      controls and focuses the amount input when Custom is picked.
- [x] 4. Verify (typecheck + build:web), bump placeholder, commit,
      push dev.
