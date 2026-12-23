# Fix: Dashboard panels in two columns

## Goal
Dashboard panels always tile in two columns — remove the
three-column tier added for wide windows; below ~52rem of
content width they stack in one column so cards stay readable.

## Subtasks
- [x] 1. CSS (`app/src/style.css`)
      Drop the `@container (min-width: 84rem)` three-column rule
      from `.dashboard-body`; keep two columns from 52rem of
      container width (viewport media-query fallback unchanged).
- [x] 2. Verify and push
      `bun run build:web`; commit and push `dev`.
