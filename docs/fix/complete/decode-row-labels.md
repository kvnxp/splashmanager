# Fix: label the decode window values

## Goal
The decode readout `512 / 17,388 / 262,144 tok` is unlabeled — a
user cannot tell which value is generated tokens, current window,
or max window. Add short indicators (`gen` / `ctx`) and a title
tooltip spelling out the three values, on both the Splash and
llama.cpp decode rows.

## Subtasks
- [x] 1. Splash decode segment: `gen N · ctx current / max tok`
      with a title tooltip on the stats span.
- [x] 2. llama.cpp decode row: same labels + tooltip.
- [x] 3. Verify (typecheck + build:web), bump placeholder, commit,
      push dev.
