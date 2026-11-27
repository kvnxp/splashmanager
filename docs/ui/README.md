# Splash App — UI Reference (for an improved replica)

Source: `app/Sources/Splash/` (~10,700 lines Swift + ~1,500 lines web transcript resources).
This folder documents the entire UI so a replica can be built and improved.

- [`app-ui.md`](app-ui.md) — every screen, view, navigation, state management, chat, server management
- [`design-system.md`](design-system.md) — colors, typography, motion, custom components, transcript web design

## One-paragraph summary

A single-window macOS app (SwiftUI, `@Observable` state, no NavigationStack) with two sections
switched by a segmented toolbar pill: **Server** (model management, download, launch options,
status/activity) and **Chat** (sidebar chat list + WKWebView-rendered markdown transcript +
native composer). A bottom drawer hosts Terminal (SwiftTerm) and Logs. A `MenuBarExtra`
panel mirrors model switching and status. The app owns the model server lifecycle: it
spawns/kills the Python server + engine process, polls status, and parses logs into UI events.
