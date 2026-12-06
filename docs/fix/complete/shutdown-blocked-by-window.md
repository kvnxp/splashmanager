# Fix: SplashManager blocks system shutdown

## Goal
Allow macOS to finish logout, restart, and shutdown when SplashManager is
running, while preserving the current behavior of hiding the window for
ordinary window closes.

## Subtasks
- [x] 1. Synchronize quit state with the application lifecycle
      Set the shared quit flag from `mygo.App.OnBeforeQuit`, not only from the
      tray menu callback, so window close handlers allow application and system
      shutdown sequences to complete.
- [x] 2. Verify the application lifecycle change
      Build and test the Go application, then complete this fix record after
      confirming the quit-path behavior remains intact. `go build ./...`,
      `gofmt -d main.go`, and `go test ./...` pass from `app/`.
