# Task: Request filter rules (exclude/include via context menu)

## Goal
Let the user silence noise and focus the unified request log: right-click
a request to exclude its path or show only it; manage arbitrary pattern
rules in a modal; rules persist across sessions. Main use case: the app's
own `/rpc` bridge traffic and `/assets/*` floods drown real API calls in
the ring — exclusion rules keep the log useful.

## Subtasks
- [x] 1. Go bindings: persistent filter rules
      `LogFilterRules{Include, Exclude []string}` + `API.LogFilters()` /
      `API.SetLogFilters()` in `app/splash/client.go` (setting
      `log_filters`, JSON). Regenerate `src/mygo.ts`.
- [x] 2. UI: right-click context menu
      Context menu on request lines: "Exclude <path>", "Show only
      <path>", "Manage filters…". Left click keeps opening the detail
      modal. Menu positioned at the cursor, closes on outside click/Esc.
- [x] 3. UI: filtering + management modal
      Pattern matching (`*` wildcard, exact match otherwise); include
      list non-empty → only matching paths show; exclude wins. Rules
      load/save through the bindings; a filter-count button in the
      toolbar opens the management modal (remove rule, clear all, add
      arbitrary pattern with include/exclude choice).
- [x] 4. Verify and ship
      `go test ./splash/` (compile), `npm run typecheck`,
      `npm run build:web`; docs row update; version bump; push to `dev`.