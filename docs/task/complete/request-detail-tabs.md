# Task: Request detail modal with tabs and header capture

## Goal
The Logs request-detail modal should show everything about a request —
not just timing and bodies — organized by tabs. The router daemon must
capture request/response headers (opt-in, same switch as bodies) so the
modal can offer: Overview (timing/status), Request (headers in + body
in), Response (headers out + body out).

## Subtasks
-[x] 1. Router captures headers
      `routerd/routerd.go`: `apiRecord` gains `req_headers`/`res_headers`;
      `headerText` helper renders headers as "Key: value" lines;
      `statusRecorder` snapshots response headers at WriteHeader (and on
      the implicit 200 in Write); `recordFinished` and `proxyLogged`
      capture request headers; refusals in `authed` honor the capture
      toggle too. Gated by the existing CaptureBodies setting. Test:
      headers recorded for a normal request and a refusal.
-[x] 2. Bindings
      `RequestRecord` in `app/splash/client.go` gains `ReqHeaders` /
      `ResHeaders`; regenerate `src/mygo.ts`.
-[x] 3. UI: tabbed detail modal
      `src/views/logs.ts` `openReqDetail`: tabs Overview / Request /
      Response; Request shows headers-in + body-in, Response shows
      status + headers-out + body-out; clear "(not captured — enable …)"
      hints. Log-settings toggle description mentions headers.
-[x] 4. Verify and ship
      `go build ./...`, `go vet ./...`, `CGO_ENABLED=0 go test ./routerd/`,
      `npm run typecheck`, `npm run build:web`; docs row; version bump;
      push to `dev`; swap the running daemon so the app adopts it.