# Fix: format bodies in detail modal; raw checkbox for streams

## Goal
Request/response bodies in the detail modal must be readable: JSON
pretty-printed, event streams reassembled into one clean JSON, with a
"Raw" checkbox to flip back to the untouched body. (The reassembled
view existed but bodies showed as single-line raw text, and the raw
stream hid behind a <details> element.)

## Subtasks
- [x] 1. Formatting + Raw toggle in `logs.ts`
      Bodies render pretty-printed JSON (or the reassembled stream);
      when the shown text differs from the raw body, a "Raw" checkbox
      above the body toggles between formatted and raw. Applies to
      Body in and Body out. Fetch failure shows an explicit note.
- [x] 2. Hardier SSE reassembly in `sse.ts`
      Skip unparseable chunks instead of giving up (truncated tails
      still reassemble); detect Anthropic streams by payload `type`
      with or without `event:` lines; accept OpenAI chunks that carry
      choices even without the `.chunk` object suffix.
- [x] 3. Verify and ship
      Node checks (old + new cases), `npm run typecheck`,
      `npm run build:web`, confirm the running app binary carries the
      `APIRequest` binding; version bump; push to `dev`.