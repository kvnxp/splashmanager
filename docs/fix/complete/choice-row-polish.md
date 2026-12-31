# Fix: professional polish for choice rows + parameter grid

## Goal
Reported: the 3-column choice row looks ugly — under a preset, two
empty disabled boxes (amount + unit, placeholders showing) occupy
half the field and read as broken controls; preset labels truncate
in the shrunken first column. Parameter rows in the model modal
are also cramped (tight grid gap, no separators, inconsistent
control heights).

## Subtasks
- [x] 1. State-driven choice row: preset = select at full width;
      Custom… = select compacts and amount+unit reveal inline
      (fade/slide, reduced-motion safe). No visible disabled
      empties. `paintChoiceCustom` toggles `.choice-custom-on`.
- [x] 2. Amount inputs get tabular-nums right-aligned numeric
      styling; unit select fixed basis; modal controls uniform
      1.75rem height, placeholder/disabled/focus polish.
- [x] 3. Parameter grid polish: hairline row separators, roomier
      padding, label weight/color + info-icon alignment; sane
      choice-row width in Settings rows (no truncation).
- [x] 4. Verify (typecheck + build:web), bump placeholder, commit,
      push dev.
