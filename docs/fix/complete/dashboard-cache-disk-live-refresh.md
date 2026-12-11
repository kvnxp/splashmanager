# Fix: Cache & Disk stats live-refresh in the Dashboard

## Goal
The Dashboard "Cache & Disk" section (files / size / free disk) only reloaded
when the view mounted or after the user cleared the cache — the 2 s poll
refreshed engine metrics and status but never the cache numbers, so the cards
stayed stale while the cache grew.

## Subtasks
- [x] 1. Poll `API.cacheStats()` every 2 s inside the Dashboard interval
       (`dashboard.ts`), so the section refreshes with the rest of the live
       metrics instead of only on mount / after clear.
- [x] 2. Verify: `tsc --noEmit`, `go build ./...`, and rebuild the embedded
       UI bundle (`npm run build:web`) so the change is served from the relay.
