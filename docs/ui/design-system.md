# Splash App UI — Design System

## Layout primitives (custom, built on SwiftUI + AppKit)

| Primitive | File | What it does |
|---|---|---|
| `Offered` | MainView.swift | Window content wrapper |
| `WithSidebar` | ChatScreen.swift | HStack, animated width collapse, width 280 |
| `WithDrawer` / `Slide` | Drawer.swift | Bottom drawer, animatable height, drag divider |
| `ChatColumn` | ChatScreen.swift | Custom `Layout`: composer pinned bottom or 1/3 mark; alignment IDs `.composerTop`/`.composerPlain` |
| `WholePoints` / `ToolbarProbe` | MainView.swift / ChatScreen.swift | Pixel-aligned toolbar title |
| `AppKitScroll` | Scrolling.swift | AppKit-backed scrolling for grouped pages |
| `GroupedPage` / `GroupedSection` | Grouped.swift | Cards: `quaternarySystemFill` bg, cornerRadius 11, inset 10, row padding 10, hairline separators; page margin 20, spacing 20; `GroupedLabeledContent`, `GroupedSwitch` mini toggle |

## Color

- Single accent: `Color.splash` (Mark.swift:79) —
  dark: displayP3 (0.345, 0.902, 0.878) (teal `#59E6E0`-ish);
  light: deepened (0.055, 0.604, 0.588).
- Everything else system semantics: `.secondary`, `.quaternary`, `.separator`, `.tint`,
  `.red`/`.orange` for limits (context ring, over-limit attachments).
- Popup ground: custom NSColor — white / white 0.17 in dark.
- Full dark mode support (colorScheme-driven pill/track fills, terminal appearance).

## Typography

- System throughout: `.callout`, `.subheadline`, `.caption`, `.headline`, `.title2`.
- `monospacedDigit` for activity figures.
- MonospacedSystemFont: 11 pt (logs), 12 pt (terminal); monospaced for model IDs.
- Composer field: 15 pt system font, lineSpacing 3.

## SF Symbols used

sidebar.left, terminal, plus, magnifyingglass, xmark.circle.fill,
checkmark.circle.fill, chevron.up.chevron.down (`MenuChevron` 9 pt semibold),
chevron.right/down, ellipsis, doc.on.doc/checkmark (`CopyGlyph`), doc.text,
exclamationmark.triangle.fill (multicolor), info.circle, folder, arrow.up, stop.fill,
photo, checkmark.circle, externaldrive, arrow.clockwise/doc.text (page glyphs).

## Motion (`Motion.swift`)

| Token | Value |
|---|---|
| `quick` | easeOut 0.12 s |
| `settle` | `.spring(Spring.smooth(duration: 0.24))` |
| `glide` | `.smooth(duration: 0.4)` |
| `comingAndGoing` | asymmetric transition: insert opacity delayed 0.24 s, removal instant |

- Hover highlights instant (no fade).
- Reduce Motion honored (`Motion.reduced`).
- `StatusMark` = animated `SplashMark` shape: 30 fps TimelineView, 1.6 s rise-fall wave
  while loading; states: off = tertiary surface, on = splash color, asleep = 0.4 opacity,
  failed = warning icon.

## Custom button styles / controls

- `HoverStyle` (HoverStyle.swift): instant quaternary highlight; variants `.hover`,
  `.hoverFlush`, `.hoverRow(hovered:)`, `hoverRowAligned()`.
- `InkCircle`: 28 pt filled circle send/stop button with `.symbolEffect(.replace)`.
- `RowMenuButton`: ellipsis menu that appears on hover.
- `CopyButton`: doc.on.doc → checkmark for 1.5 s.
- `DisclosureRow`, `ChoicePicker` (custom `PopupMenu` NSPanel menus — keyboard nav,
  one open at a time), `OptionField` ring style for text fields.

## Transcript web design (WKWebView)

Resources: `app/Sources/Splash/Transcript/` (~1496 lines):
- `transcript.html` + `transcript.css/js` — message list, incremental
  `show(json)`/`update(json)` API, "Scroll to Latest", copy buttons, "Ask Again" line,
  SF Symbols injected as base64 `Glyph` masks.
- `page.css/js` — page shell.
- `markdown.css/js` — markdown-it + highlight.js, scripts supplied by the runtime
  (`Runtime.markdownScripts`), CSP locked.
- Images served through custom `chat-image://` scheme handler (`ChatImages`).
- Streaming updates flushed in ~50 ms batches from `ChatStore.stream`.
- For pixel-for-pixel replication, pull exact spacing/colors from the CSS files directly
  (skimmed here, not quoted).

## Replica improvement candidates (design)

1. Tokenized theme (light/dark/accent) instead of one hardcoded `Color.splash`.
2. Native markdown rendering with per-token streaming animations (the WKWebView path
   throttles at 50 ms and repaints HTML).
3. Motion tokens are good — keep the spring/ease vocabulary but expose Reduce Motion
   more granularly.
4. Grouped card system is iOS-settings-like; a denser "pro" layout option would suit
   power users (request inspector, kernel/memory stats surfaced from `/status` and `/metrics`).
