# Task: Exit options in the menu and tray

## Goal
Closing the app must offer an explicit choice, from both the web UI and the
menu-bar tray: "Exit front" closes the app while the engine keeps serving in
the background (the router stays while the engine lives), "Exit complete"
unloads the model first and then closes the app (the router exits once the
engine is gone). The web UI gets an Exit button at the bottom of the sidebar
opening a dialog with both options; the tray's Quit becomes a submenu with
the same two options.

## Subtasks
- [x] 1. Go: `API.ExitApp(complete bool)` — unloads the model first when
      complete, then runs the quit sequence through a `SetExit` hook
      installed by main (same pattern as `SetRouterSync`). The tray's Quit
      item becomes a submenu: "Exit front" / "Exit complete", both routed
      through `API.ExitApp`.
- [x] 2. Web: regenerate `src/mygo.ts` (`mygo generate`) so the bridge
      exposes `exitApp`; add the sidebar-bottom Exit button and a dialog
      showing the loaded-model state with "Exit front" and "Exit complete"
      actions calling `API.exitApp`.
- [x] 3. Verify: go build/vet/test green (incl. `TestExitApp`: the quit
      hook runs on exit front; a failed unload blocks exit complete),
      typecheck green. The GUI/tray click-test is left to the user — the
      running production app predates this change and must be rebuilt
      (`npm run build:web && mygo build`) to pick it up.