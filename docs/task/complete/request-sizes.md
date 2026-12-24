# Task: request/response sizes in the log list

## Goal
Show what each request weighs right in the request list — request
size and response size per line — so traffic can be eyeballed without
opening the detail modal. The sizes already ride every record
(`req_bytes`/`res_bytes`); this is display only, reusing the
`bytes()` formatter from `src/format.ts`.

## Subtasks
- [x] 1. Sizes in the list line
      `src/views/logs.ts`: `reqText` appends `req <size> · res <size>`
      (in-flight records show `req <size>` only, response pending).
- [x] 2. Formatted sizes in Overview
      The Overview tab's Bytes row uses the same `bytes()` formatter
      instead of raw byte counts.
- [x] 3. Verify and ship
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`.