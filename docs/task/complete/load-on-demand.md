# Task: load-on-demand from generation requests

## Goal
A message for a registered model must not dead-end with 503: the relay
triggers the model load itself and tells the client to retry.

## Subtasks
- [x] 1. `Service.AutoLoad(modelID) (reason string, retry bool)`
      (app/splash/client.go) — "" = the model is (being) served, proxy it;
      otherwise a 503 body text:
      - `ready`/`starting` + same model → "" (proxy).
      - `ready`/`starting` + different model → "another model is loaded
        (…)", no retry (an on-demand switch would kill the other model's
        in-flight requests — switching stays a UI action).
      - not running + unknown model → "unknown model", no retry.
      - not running + known model → starts `LoadModel` in a goroutine
        (one in flight at a time, `autoID` guard) and returns
        "model loading", retry=true. Logged as `auto-load <id> ended:
        <status>`.
- [x] 2. The relay asks before proxying generation
      `applyProfile` now returns the request's model id; `proxy` calls the
      hook (registered via `SetAutoLoad`, set in main.go) for the
      generation paths: non-empty reason → 503
      `model_not_served: <reason>`, plus `Retry-After: 10` when the load is
      in flight. Empty reason → proxy as usual.

## Verification
- `TestAutoLoad` (unknown / stopped-known triggers the load + the flag
  clears / same model proxies / different model refuses without retry),
  `TestProxyAutoLoad` (503 + Retry-After: 10 + body; empty reason →
  proxied). Full suite green.
- E2E mock: 1st message while stopped → `503` + `Retry-After: 10` +
  "model loading", engine auto-starts; after ready → `200`; message for an
  unknown model while another is loaded → "another model is loaded".

## Skipped (deliberate)
- No blocking until ready (a 35B load takes minutes; clients time out) —
  503 + Retry-After is the gateway-standard pattern.
- No on-demand model switch (see above).
