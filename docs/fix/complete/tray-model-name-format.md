# Fix: Tray menu shows model name in <provider>/<modelname> format

## Goal
The tray menu's "Model" item was showing just "ready" as the subtitle instead of
the actual model name. Now it displays the model name in `<provider>/<modelname>`
format, derived from the model's path parent folder.

## Subtasks
- [x] 1. Update modelSync in main.go to derive display name
      When updating the tray menu, look up the model in the registry, derive the
      provider from the path's parent folder, and use `<provider>/<modelname>` as
      the subtitle for the "Model" menu item.
- [x] 2. Add strings import to main.go
      Added `strings` package to import for `strings.Split`.
- [x] 3. Verification
      `go build` succeeds, `bun run typecheck` and `bun run build:web` pass,
      `go test ./...` passes.