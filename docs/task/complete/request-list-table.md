# Task: request list as an aligned table

## Goal
Render the requests list as a table with aligned columns (time,
method, path, status, duration, total size, model, thinking) instead
of one flowing text line per request, with a sticky header row in the
requests-only view. Rows stay click → detail and right-click →
filter rules; grid rows align even when interleaved with log lines in
the "all" source.

## Subtasks
- [x] 1. Grid rows + header in `logs.ts`
      `reqLine` emits one cell per column (path/model ellipsized with
      full text in `title`); `renderReqs` prepends a sticky header row
      when the filtered list is non-empty.
- [x] 2. Grid CSS in `style.css`
      `.log-requests` becomes a fixed-template grid (numeric columns
      right-aligned, errors tint the status cell); `.log-head` sticky
      header style on the container background.
- [x] 3. Verify and ship
      `npm run typecheck`, `npm run build:web`; version bump; push to
      `dev`.