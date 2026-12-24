# Task: SSE reassembly and untruncated body capture

## Goal
The request-detail Response tab must show event-stream responses as one
clean, pretty-printed JSON (deltas merged), not raw `data: {...}` lines,
and captured bodies must not be truncated at 16 KB — real responses are
kept whole (the modal scrolls), with a global memory budget and a
sanity cap only for pathological streams.

## Subtasks
- [x] 1. Router: keep bodies whole
      `routerd/routerd.go`: drop the 16 KB `bodyCap`/`truncateForLog`
      truncation; `statusRecorder` accumulates the full response with a
      64 MB sanity cap (marker shown only if exceeded); add a 256 MB
      global body budget across the ring — when a new body would not
      fit, the oldest stored bodies are evicted first (newest request
      always keeps its bodies). Update tests; add budget-eviction test.
- [x] 2. UI: reassemble SSE streams
      New `src/sse.ts`: parse SSE events, merge OpenAI chat/completion
      chunks (content + reasoning_content deltas, finish_reason, usage)
      and Anthropic message streams (content_block deltas) into one
      pretty-printed JSON; return null for unknown shapes (raw fallback).
      Response tab shows "Body out (stream reassembled)" + a collapsible
      raw stream. Settings text updated (no more 16 KB claim).
- [x] 3. Verify and ship
      `go build ./...`, `go vet ./...`, `CGO_ENABLED=0 go test ./routerd/`,
      `npm run typecheck`, `npm run build:web`; docs; version bump; push
      to `dev`; swap the running daemon.