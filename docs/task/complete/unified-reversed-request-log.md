# Task: Unified reversed request log

## Goal
Unify the Logs view's "api" and "requests" sources into a single
request list, show newest entries first, let the endpoint filters
distinguish request kinds (chat, completions, messages, models,
utility, web, rpc), and keep the click → modal with request/response
bodies.

## Subtasks
- [x] 1. Reverse the log lists
      All Logs view lists render newest first: text log sources render
      the chronological `shown` array reversed, live lines prepend;
      the request list renders the ring newest first. Remove the
      scroll-to-bottom auto-scroll. Copy stays chronological
      (oldest → newest) as a standard export.
- [x] 2. Unify "api" and "requests"
      Drop the "api" source button; the router's request ring (which
      now records every method and path) is the single request list,
      shown under the "requests" button while the Requests toggle is
      on. The relay's text access lines keep appearing under "all".
- [x] 3. Endpoint filters by request kind
      Extend the endpoint filter so the unified list can be filtered
      by kind: all, chat, completions, messages, models, utility
      (/status, /metrics, /tokenize, /apply-template, /ready), web
      (/, /assets/*, /shim.js), rpc (/rpc, /events, /auth), other.
- [x] 4. Click → request/response modal
      Request lines stay clickable and open the detail modal (time,
      method/path, status, duration, bytes, and the captured request
      and response bodies when body capture is on).
- [x] 5. Verify and ship
      `npm run typecheck`, `npm run build:web`; update docs where the
      Logs sources are described; version bump and push to `dev`.