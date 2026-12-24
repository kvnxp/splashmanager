# Fix: list shows total size per request

## Goal
In the request list each line shows ONE size — the request total
(req + res) — instead of separate req/res figures. Inside the detail
modal everything stays split as it is (Overview Bytes row and the
per-section tab sizes).

## Subtasks
- [x] 1. Total in the list line
      `src/views/logs.ts`: `reqText` shows `total <size>` (sum of both
      directions; in-flight records show the request size alone since
      the response is still arriving).
- [x] 2. Verify and ship
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`.