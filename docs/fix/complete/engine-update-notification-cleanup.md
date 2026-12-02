# Fix: clean up dismissed engine notifications

## Goal
Remove the empty notification container after dismissing updates and avoid white backgrounds on notification cards.

## Subtasks
- [x] 1. Hide and clear the floating notification container when the last notification is removed.
- [x] 2. Keep each notification card themed and make only the outer floating container transparent.
- [x] 3. Typecheck and build the web app, then move this fix file to `docs/fix/complete/`.
