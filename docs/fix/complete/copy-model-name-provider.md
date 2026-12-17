# Fix: Copy model name includes provider

## Goal
The copy button previously copied the registry id, which for local models is
just the folder name without the provider. Now it copies `<provider>/<modelname>`
derived from the model's parent folder via `repoOf`, falling back to the registry
id when no parent folder exists.

## Subtasks
- [x] 1. Update the copy button to use `repoOf(m) ?? m.id` instead of `m.id`
      The `repoOf` function already derives `<parent>/<folder>` from the model
      path when the registry id lacks a slash. The tooltip now shows the exact
      string that will be copied.
- [x] 2. Verification
      `bun run typecheck` and `bun run build:web` pass.