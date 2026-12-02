# Fix: engine update counter is not callable

## Goal
Restore the Dashboard engine-update bell after notifications are added or dismissed.

## Subtasks
- [x] 1. Preserve `__splashEngineUpdates.count` as a function and remove mutations that replace it with a number.
- [x] 2. Render the engine-update bell as a real SVG element instead of a text string.
- [x] 3. Verify the web app builds and typechecks, then move this fix file to `docs/fix/complete/`.
