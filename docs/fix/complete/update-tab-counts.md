# Fix: update counts on tabs (sidebar + kind tabs)

## Goal
The startup check toasts "1 model update available" while the
Models list shows nothing: the update belongs to a draft, and the
list opens on the `mlxgguf` tab which excludes drafts. Make update
availability discoverable from anywhere: a count badge on the
sidebar Models item, and `(n)` counts on the kind tabs
(MLX+GGUF / MLX / GGUF / Draft / All) for the buckets that have
updates.

## Subtasks
- [x] 1. `models.ts`: bucket counts derived from the update map in
      `syncModelUpdates`; repaint kind-tab labels as
      `Label (n)` when n > 0 (in render, after syncing).
- [x] 2. `models.ts`: export `applyModelCheckResults` (shared by the
      Check button and the app startup check) and a count listener
      notified on every map change.
- [x] 3. `app.ts`: sidebar Models badge (warn tone, mirrors the
      downloads badge) driven by the listener; startup check feeds
      `applyModelCheckResults` so the badge/map are correct before
      the Models view is ever opened.
- [x] 4. Verify (typecheck/build:web + Go tests untouched suite),
      bump placeholder per rule, commit, push dev.
