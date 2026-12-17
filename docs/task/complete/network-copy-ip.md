# Task: Copy IP buttons in the Network section

## Goal
Let the user copy an interface's IP (or the loopback URL) straight from the
Network section's listener rows, so it can be pasted into API clients.

## Subtasks
- [x] 1. Shared clipboard helper
      Moved `copyToClipboard` (navigator.clipboard + textarea/execCommand
      fallback) into `src/ui.ts` returning a boolean; `models.ts` now uses
      it via a local `copyModelName` wrapper that keeps its Toast/alert.
- [x] 2. Copy buttons in the Network section
      In `settings.ts` `networkSection()`: a "Copy" ghost button next to the
      listening badge on every row — loopback copies its full URL
      (`http://127.0.0.1:<port>`), interface rows copy the bare IP. Toast on
      success, alert when both clipboard APIs fail.
- [x] 3. Verification
      `bun run typecheck` and `bun run build:web` pass.