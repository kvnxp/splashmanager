# Fix: method badges + row hover in the requests table

## Goal
Two UX touches on the request table: hovering a row highlights it,
and the method column renders as a colored badge (POST blue, GET
green, PUT/PATCH amber, DELETE red, anything else gray) so the verb
reads at a glance.

## Subtasks
- [x] 1. Badge + hover in `logs.ts` / `style.css`
      Method cell carries a `.badge-method` span keyed by verb;
      `.log-requests:hover` (except the header) tints the row; method
      column widened so badges like DELETE fit without clipping.
- [x] 2. Verify and ship
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`.