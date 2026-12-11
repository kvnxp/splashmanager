# Task: API request log in the Logs view

## Goal
Let the user watch the requests hitting the public API (`/v1/*`) from the
Logs section: a settings button opens a modal of checkboxes; enabling
"API requests (/v1/*)" shows the captured requests and their results in the
log, with filter buttons (endpoint, status) that only exist while the check
is on; unchecking hides the data and the filters again.

## Use-case analysis
- **Debugging an API client integration** — the user wires an app to the
  API and needs to see what actually arrived: method, path, status, latency,
  and (opt-in) the request/response payloads. The router is the only
  component in the path of `/v1/*` on the public port (app → router →
  engine), so capture lives in the router.
- **Error triage** — filter buttons for status (2xx/4xx/5xx) and endpoint
  (chat/completions, completions, messages, models, other) find failing or
  unexpected calls fast.
- **Usage checks** — the model column and per-request duration answer
  "which models am I hitting and how fast".
- **Privacy & performance** — metadata (path, model, status, duration, byte
  counts) is cheap and always captured in a bounded ring (last 500 requests,
  router memory only). Bodies contain prompts/completions, so they are
  opt-in via a second checkbox, truncated to 16 KB per side, and gated by
  the router state (`capture_bodies`) so the router honors the toggle within
  ~1 s without a restart.
- **Lifecycle** — the ring lives in the router process (survives app
  restarts while the engine lives); the toggles persist in the app settings
  table; the Logs view polls the router while open (3 s) and appends only
  new records (seq-based, ring-rotation aware).
- **Remote browser** — the Logs view works through the relay RPC bridge:
  the app backend polls the router server-side, so remote browsers get the
  same data with the same auth as everything else.

## Subtasks
- [x] 1. Router: capture `/v1/*` requests into a ring buffer (metadata
      always; bodies when `routerstate.CaptureBodies`), expose
      `GET /logs/requests` and `POST /logs/requests/clear` (Bearer-authed
      like the API paths); `applyProfile` returns the requested model id and
      the body for capture; a status-recording ResponseWriter captures the
      status, byte counts and (opt-in) the response stream, forwarding
      Flush/Unwrap so SSE keeps working.
- [x] 2. App: `routerstate.CaptureBodies` wired from the
      `log_request_bodies` setting; API methods `LogRequests`,
      `SetLogRequests`, `LogRequestBodies`, `SetLogRequestBodies` (persisted,
      the bodies setter syncs the router) and `APIRequests`/
      `ClearAPIRequests` polling the router; regenerate `src/mygo.ts`.
- [x] 3. Web: Logs view — gear button opening a "Log settings" modal with
      the two switch checkboxes; when enabled, a "requests" source button
      plus endpoint/status filter buttons appear (gone when disabled);
      request lines render with time/endpoint/status/duration/model and open
      a detail modal (bodies when captured); Copy/Clear work contextually.
- [x] 4. Verify: go build/vet/test green (new `TestStatusRecorder`,
      `TestStatusRecorderFlushUnwrap`, `TestRequestRing`,
      `TestTruncateForLog`), typecheck green. Live probes: `/logs/requests`
      answers 401 without the key; a real `/v1/chat/completions` request
      through the router shows up in the ring with status 200, duration and
      byte counts; bodies absent with capture off and present on both sides
      with capture on (toggle reverted afterwards).