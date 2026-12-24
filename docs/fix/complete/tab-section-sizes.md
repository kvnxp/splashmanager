# Fix: sizes inside the detail modal tabs

## Goal
Each section in the request-detail tabs shows its own size next to
its title (Headers in/out, Body in/out), so the weight split between
headers and body is visible without counting bytes by hand. Sizes are
true byte lengths (UTF-8) of the captured text, formatted with the
existing `bytes()` helper.

## Subtasks
- [x] 1. Section titles carry their size
      `src/views/logs.ts`: a byte-length helper (shared TextEncoder);
      `section()` (headers) and `bodySection()` (bodies, raw capture
      size) append `· <size>` to their titles.
- [x] 2. Verify and ship
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`.