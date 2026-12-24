# Fix: record refused /v1/* calls (unknown endpoints included)

## Goal
The user wants EVERY request visible, including calls to endpoints that
do not exist. Live probe found refused `/v1/*` calls (401) never landed
in the ring: `recordAll` skips `/v1/*` generation paths (proxyLogged
records them in flight), but auth refusals never reach proxyLogged.

## Subtasks
- [x] 1. Record /v1/* auth refusals
      `authed()` now records the refusal itself for `/v1/*` paths
      (except `/v1/models`, which recordAll owns): status 401, method,
      path, arrival-time start. Other-path refusals stay with recordAll
      (no double records).
- [x] 2. Test
      `TestV1RefusalRecorded`: POST /v1/chat/completions with a bad key
      lands in the ring once with 401 + method; a refused non-/v1/*
      API path (/status) is recorded exactly once by recordAll.
- [x] 3. Verify and ship
      `go build`/`go vet`/`go test ./routerd/` green; live probe on
      :8080 confirmed `PUT /v1/whatever` 401, `POST /v1/chat/completions`
      401 and unknown paths (`/ruta-inventada-999`) all recorded; old
      daemon replaced so the app runs the new code. Version bump, push
      to `dev`.