# Task: Display model names as <provider>/<modelname> in the UI

## Goal
Show model names in the `<provider>/<modelname>` format throughout the UI,
derived from the model's path parent folder, so users can easily identify
the provider and model together.

## Subtasks
- [x] 1. Add a `displayName` helper in models.ts
      Created `displayName(m)` which uses `repoOf(m) ?? m.id` to derive the
      `<provider>/<modelname>` format from the path's parent folder, falling
      back to the registry id when no parent exists.
- [x] 2. Update model list rendering
      Changed the main model list to display `displayName(m)` instead of `m.id`.
- [x] 3. Update modal titles and toast messages
      Updated all user-facing strings that show the model name:
      - Missing files modal title
      - Loading toast
      - Loading failed error modals (3 locations)
      - Load failed error modal
      - Delete confirmation modal title and body
      - Detail modal title
      - Engine wizard title
- [x] 4. Verification
      `bun run typecheck`, `bun run build:web`, and `go test ./...` all pass.