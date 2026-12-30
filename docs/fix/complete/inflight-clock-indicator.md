# Fix: clock indicator for in-flight requests

## Goal
Still-running endpoints (e.g. an unfinished event stream) must read
as "not done yet" at a glance: the status cell shows a ⏰ instead of
the bare `…`, and the modal's Overview Status mirrors it.

## Subtasks
- [x] 1. ⏰ in list + Overview
      `src/views/logs.ts`: in-flight status cell renders ⏰ (title
      "in flight"); Overview Status shows `⏰ in flight`. Copy text
      stays plain.
- [x] 2. Verify and ship
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`.