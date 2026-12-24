# Fix: in-flight rows never refresh to their final status

## Goal
A request seen while in flight (⏰) must flip to its real status when
it finishes. Root cause: `pollRequests` only appended records with
`seq > seenSeq`, so the finished version of an already-seen seq was
dropped forever (status, duration and sizes frozen at first sight —
also froze daemon-restart seq resets). The ring is authoritative and
bounded (≤2000 metadata records), so each poll adopts it wholesale;
updates land within one 3 s poll tick.

## Subtasks
- [x] 1. Wholesale ring adoption in `pollRequests`
      `src/views/logs.ts`: replace the seq-append merge with
      `reqs = all` (+ empty-ring handled by the same assignment);
      drop the now-unused `seenSeq` state and its clear-handler reset.
- [x] 2. Verify and ship
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`.