# Fix: browser requests to the models endpoint return HTML

## Goal
Keep the public web shell restricted to `/` so browser requests to `/v1/models` always receive JSON.

## Subtasks
- [x] 1. Restrict the HTML fallback to the exact root path.
- [x] 2. Add a regression test for `/v1/models` with an `Accept: text/html` header.
- [x] 3. Run the API server tests and web build.
