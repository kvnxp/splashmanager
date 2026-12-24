# Fix: logs poll payload blows up app memory

## Goal
The request list poll must stay tiny. Symptom: app RSS climbed past
12 GB. Root cause: `/logs/requests` returned full bodies (362 MB per
poll once captures grew), and that payload travelled back over the
`/rpc` bridge, whose 64 MB responses were recorded as bodies — a
feedback loop eating the whole 256 MB budget and churning the heap
every poll.

## Subtasks
- [x] 1. Router: metadata-only list + single-record detail
      `routerd/routerd.go`: `listRequests` strips bodies/headers;
      new `GET /logs/request?seq=N` returns one full record; body
      capture disabled for `/rpc` (internal plumbing); `clearRequests`
      resets the body budget counter. Add endpoint tests.
- [x] 2. Client + UI: fetch detail on click
      `splash/client.go`: add `APIRequest(seq)`; regenerate bindings.
      `src/views/logs.ts`: `openReqDetail` fetches the full record by
      seq before opening the modal (falls back to the list record).
- [x] 3. Verify and ship
      `go build ./...`, `go vet ./...`, `CGO_ENABLED=0 go test ./routerd/`,
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`; swap the daemon and confirm the poll payload is small.