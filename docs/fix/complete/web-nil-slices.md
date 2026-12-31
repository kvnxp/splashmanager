# Fix: nil slices/maps break the web UI (load crash)

## Goal
Reported: from the remote web UI, Load after editing parameters
throws `TypeError: can't access property "length", missing is
null`. Root cause: Go `nil` slices serialize to JSON `null` over
the web RPC (desktop bridge returns `[]`, masking it).
`MissingLoadPaths` returns a nil slice when nothing is missing, so
`missing.length` in `doLoad` crashes — in the healthy case, before
the load even starts.

## Subtasks
- [x] 1. Backend: `MissingLoadPaths` returns an initialized slice;
      audit other list-returning API methods for the same pattern
      (`var x []T` returns, nil maps) and fix every hit.
- [x] 2. Frontend defense: `doLoad`/`doUnload` (and the update
      check) tolerate a resolved `null` with `?? []` / `?? {}`.
- [x] 3. Regression test: `MissingLoadPaths` JSON-marshals to `[]`,
      not `null`, when nothing is missing.
- [x] 4. Verify (go vet/test + typecheck + build:web), bump
      placeholder, commit, push dev.
