# Splash App UI — Screens, Navigation, State

App: SwiftPM macOS app, bundle `io.github.paperniuk.splash-m1`. Sources in `app/Sources/Splash/`.

## File inventory (complexity map)

| File | Lines | Role |
|---|---|---|
| `Composer.swift` | 903 | Draft model + composer UI (attachments, model/thinking menus, context ring) |
| `ServerView.swift` | 889 | Server screen (models, downloads, activity, notices) |
| `Server.swift` | 831 | `Server` @Observable — phase machine, status polling, log parsing |
| `AppState.swift` | 796 | Root state object |
| `Chats.swift` | 795 | `ChatStore` (conversations, streaming) + `ChatClient` (HTTP/SSE) |
| `Preferences.swift` | 741 | `Preference` keys, `ServeSettings`, `LaunchOption` catalog, `ModelFamily`, `Keychain` |
| `Drawer.swift` | 729 | `Drawer`, `TerminalSession` (SwiftTerm), log viewer |
| `ChatScreen.swift` | 646 | Chat screen, chat list/sidebar, toolbar chat title |
| `MainView.swift` | 467 | Window root, toolbar, section switch, `ServerButton`, `Figure` |
| `Runtime.swift` | 454 | Runtime locate/paths/environment |
| `LaunchOptions.swift` | 442 | Launch options card (`OptionRow`, `ChoicePicker`, `TextRow`, `FolderRow`) |
| `ChildProcess.swift` | 400 | Child process + `ChildRecord` (PID persistence) |
| `Popup.swift` | 371 | Custom `PopupMenu`/`Popup` NSPanel menus |
| `Installer.swift` | 310 | Download/check/remove models |
| `SplashApp.swift` | 297 | `@main`, `AppDelegate`, `SplashCommands`, quit flow |
| `Transcript.swift` | 267 | Transcript data model (`TranscriptMessage`) |
| `WebPage.swift` | 217 | `WKWebView` host, `Glyph` |
| `Menus.swift` | 181 | `MenuBarPanel` |
| `Scrolling.swift` | 170 | `AppKitScroll` scroll hosting |
| `Grouped.swift` | 164 | `GroupedPage`/`GroupedSection` form/card system |
| `Mark.swift` | 158 | `SplashMark` shape, `StatusMark`, `Color.splash` |
| `HoverStyle.swift` | 158 | Hover button styles, `RowMenuButton`, `CopyButton`, `DisclosureRow` |
| `ChatContext.swift` | 135 | Context token counting |
| `Catalog.swift` | 77 | Suggested-models TSV |
| `Motion.swift` | 47 | Animation tokens |
| `Updates.swift` | 36 | Sparkle |
| `Agents.swift` | 30 | Coding-agent enum |
| `Transcript/` | ~1496 | `transcript.html/css/js`, `page.css/js`, `markdown.css/js` |

## App lifecycle / entry point (`SplashApp.swift`)

- `@main struct SplashApp: App` + `@NSApplicationDelegateAdaptor(AppDelegate.self)`.
- Scenes: `Window("Splash", id: "main")` → `MainView().environment(state)`,
  `.defaultSize(width: 1120, height: 780)`, `.commands { SplashCommands }`;
  `MenuBarExtra { MenuBarPanel }` with template-image label `SplashMark.menuBarImage(serving:)`,
  `.menuBarExtraStyle(.window)`.
- `AppDelegate`: single-instance guard (another copy yields); SIGTERM → quit-without-asking;
  `applicationShouldTerminateAfterLastWindowClosed = false`.
- Quit flow: `applicationShouldTerminate` asks via `QuitQuestion` (NSAlert sheet) when
  `state.quitCost.message != nil`; otherwise waits `state.busy` with `.terminateLater`
  while `state.quit()` runs.
- **No Settings scene** — all preferences live inline on the Server screen (launch options card) + UserDefaults.

## Navigation model

No NavigationStack. One window whose content is switched by `state.section` (enum `server` / `chat`):

- `MainView` = `Offered { WithDrawer { content } }`; custom toolbar
  (`.toolbar(removing: .title)`, `.toolbarBackgroundVisibility(.hidden, for: .windowToolbar)`), min frame 800×560.
- Toolbar (placement `.navigation`): `SidebarButton` (sidebar.left), `SectionSwitch`
  (segmented pill with sliding capsule via `matchedGeometryEffect`; "Server"/"Chat"),
  `ToolbarSpacer(.flexible)`, terminal toggle ("terminal" symbol), `ServerButton`
  (status light + model name / "Downloading…" — opens Server section).
- Sheets: `CustomModelSheet` (download any HF model, `Form`/`.grouped`, width 480, regex-validated id);
  `CustomValueSheet` (custom launch-option value, width 400).
- Popovers: `OptionLabel` info.popover (width 280, arrowEdge `.bottom`).
- Alerts/confirmationDialogs: rename chat, delete chat, delete model, close terminal.
- Custom menus: `PopupMenu` → borderless `NSPanel` child window (`PopupMenu`/`PopupItem`/
  `PopupList`, keyboard nav, one open at a time) — used for model picker, choice pickers, agent menu.
- Drawer (bottom): `WithDrawer`/`DrawerView` with Terminal|Logs segmented tabs, terminal tab
  strip, drag-to-resize divider (120–640 pt, default 280).
- `MenuBarPanel` (width 300): Open Server / Open Chat, Model submenu, Stop,
  Coding Agents submenu, Quit.
- Model picker reachable in 3 places: composer `EngineSlot` popup, menu-bar panel,
  Server screen selection rows.

## State management

- SwiftUI **`@Observable` macro everywhere** (not ObservableObject). Single
  `@MainActor @Observable final class AppState` injected via `.environment(state)`;
  views use `@Environment(AppState.self) private var state` + `@Bindable` for bindings.
- `AppState` properties: `runtime`, `keychain`, `defaults`, `server: Server`,
  `installer: Installer`, `catalog: Catalog`, `chats: ChatStore`, `chatContext: ChatContext`,
  `draft: Draft`, `transcript: Transcript`, `showsSidebar` (persisted), `drawer: Drawer`,
  `showsDrawer`, `drawerHeight: CGFloat = 280`, `installed: [InstalledModel]`,
  `families: [String: ModelFamily]`, `blocker: Blocker?`, `launched`, `launchWait: String?`,
  `windowShows`, `panelShows`, `section: Section`, `options: ServeSettings` (auto-saved),
  `keyProblem: String?`, `arriving: String?`, `quitting`.
- Computed: `available`, `ready`, `serverStatus: ServerStatus{look, phrase, note}`, `status`,
  `downloadStatus`, `selection` (persisted `Preference.model`), `optionsChanged`, `checkedModel`,
  `quitCost`, `contextRequest`, `showsContext`, `contextUsage`, `canSendDraft`,
  `attachmentProblem`, `overflow`, `effort` (persisted dict), `agentFolder`, `apiAddress`,
  `serverTitle`, `awaitingVision`.
- Sub-objects also `@Observable`: `Server`, `ChatStore` (+ nested `Reply` so streaming
  redraws the transcript only), `Draft`, `Drawer`, `Installer`, `ChatContext`, `Updates`, `Popup`.
- Cross-object wiring via `@ObservationIgnored var` closures:
  `installer.installed`, `server.phaseChanged`, `server.switchRequested`,
  `transcript.askAgain`, `drawer.emptied`.

## Settings / persistence

No Settings screen. `enum Preference` UserDefaults keys + Keychain:

| Key | Content | Type/Default |
|---|---|---|
| `model` | selected model id | String |
| `localModels` | user-added local model paths | [String] |
| `localModelFiles` | per-path `{projector, draft}` | [String:[String:String]] |
| `sidebar` | chat sidebar shown | Bool, true |
| `efforts` | reasoning effort per model id | [String:String] |
| `launchOptions` | `ServeSettings.values` by flag | [String:String] |
| `serverPID` / `installerPID` | `ChildRecord`, leftover stop | pid_t |

- `ServeSettings` (Preferences.swift): `values: [String: String]` keyed by CLI flag,
  `apiKey: String?` (Keychain, service "Splash", account "API key"; passed via env
  `SPLASH_API_KEY`, never the command line), `projector`, `draft`, `registered: [String]`.
  Default port 8000; `--host 0.0.0.0` = sharesNetwork (`*.local` Bonjour apiAddress).
- **`LaunchOption.all` catalog** — sections `main "Launch Options"`, `memory "Memory"`,
  `cache "SSD Cache"`, `network "Network and Access"`, `api "API"`, `requests "Requests"`.
  Kinds: `.toggle(on:)`, `.choice(standard:choices:custom:)`, `.text(Value, list:)`,
  `.folder`, `.secret`.
  - Main: `--max-context` (Auto + 16K…256K, 1M, custom; ceiling 1,010,000),
    `--max-memory` (Auto + 8–384 GB under Mac RAM), `--max-concurrent-requests` (default 4),
    `--idle-release` (10m/30m/1h/off + custom), `--language-only`.
  - Memory: `--kv-format` (8-bit/bf16), `--state-format` (32-bit/bf16),
    `--cached-states` (8-bit/exact), `--expert-memory` (Auto/All + size),
    `--ple-memory`, `--sparse-kv-memory`.
  - Cache: `--max-cache-disk` (Auto/0/16G…), `--max-cache-disk-writes`,
    `--persistent-cache`, `--cache-dir`.
  - Network: `--port`, `--host`, `--allowed-host`, `--allowed-origin`, `--api-key`,
    `--no-webui`.
  - API: `--default-reasoning-effort` (Model's Default/none/minimal/low/medium/high/xhigh/max),
    `--thinking-token-budget`, `--thinking-end-text`, `--served-model-name`,
    `--announce-served-name`, `--sampling-default`.
  - Requests: `--request-timeout`, `--queue-size`, `--max-request-size`,
    `--max-image-pixels`, `--decode-share`, `--verify-rows`, `--disable-ane`,
    `--recalibrate-ane`, `--ane-ffn-share`, `--ane-ffn-minimum-rows`, `--prefill-mode`,
    `--prefill-bound-ms`, `--prefill-bound-scope`, `--contended-prefill-rows`,
    `--activations`, `--allow-idle-sleep`.
- Each option has `help`, `requires: [Requirement]` (dims control with reason),
  `warning(ServeSettings)->String?` (e.g. open network without API key).
  `ModelFamily` (decoded from runtime: `unusable: Set<String>`, `contextTokens`,
  `maxContextTokens`) filters options per model (`family.uses/takes/refusal/caution`).
- UI: `LaunchOptions` card — `GroupedSection`s, main options + `DisclosureRow("Advanced")`
  revealing other sections under bands; "Restore Defaults" in header; `OptionRow` with
  `OptionLabel` + info popover; `ChoicePicker` (custom `PopupMenu`), `TextRow`
  (TextField/SecureField, `.optionField()` ring style), `FolderRow`; `LanesCostNote`, `CacheOffNote`.

## Chat UI

- **Sidebar** (`ChatList`, `WithSidebar`, width 280): New Chat button ("plus"), search field
  (quaternary rounded rect, Esc clears), Select/Delete picking mode (Select All, Delete, Done),
  `ScrollView > LazyVStack` of `ChatSection` groups (Pinned/Today/Yesterday/Previous 7 Days/
  Previous 30 Days/Older; `.NSCalendarDayChanged` refresh), `ChatRow` (hover highlight,
  checkmark circles while picking, mini spinner while that chat streams, hover `RowMenuButton`
  + contextMenu: Pin/Unpin, Rename…, Delete…, Select).
- **Toolbar title**: `ChatTitle` — open chat title as a Menu (chevron.down) after a Divider,
  pixel-aligned via `ToolbarProbe` NSViewRepresentable + `WholePoints`; menu has same actions.
- **Conversation**: `ConversationView` in custom `ChatColumn` Layout (composer pinned at
  bottom, or middle-of-new-chat at 1/3 mark; alignment guides `.composerTop`/`.composerPlain`).
  Transcript = **WKWebView** (`TranscriptView` → `Transcript.page.container()`), page
  `Sources/Splash/Transcript/transcript.html` + page/transcript/markdown css+js
  (markdown-it + highlight.js injected from runtime via `Runtime.markdownScripts`); CSP locked;
  images via custom `chat-image://` scheme handler `ChatImages`; incremental updates:
  full `transcript.show(json)` / single-message `transcript.update(json)`; streaming reply
  throttled to ~50 ms flushes in `ChatStore.stream`; "Ask Again" button; SF Symbols passed
  to the page as base64 `Glyph` masks; "Scroll to Latest" button; copy buttons (1.5 s checkmark).
- **Composer** (`Composer`): notice Label (exclamationmark.triangle.fill), horizontal
  `Attachments` strip (56×56 image thumbs, PDF chips doc.text + name/pages, red when over
  limits, xmark remove), `ComposerField` = TextKit-1 `NSTextView` in `NSScrollView`
  (15 pt system font, lineSpacing 3, autosizes 22→220 pt, placeholder "Message Splash",
  Return sends / Shift-Return newline / Escape stop, paste+drop images/PDFs, own UndoManager,
  `holdsAttachments` pasteboard checks); controls row: attach "plus" (only if model
  acceptsImages), `EngineSlot` (StatusMark + model name/status + MenuChevron → `PopupMenu`
  of installed models + "Manage Models…"), `ContextRing` (14 pt ring, secondary/orange/red),
  `EffortMenu` (thinking effort popup), Send/Stop `InkCircle` (28 pt circle in Color.splash,
  arrow.up ⇄ stop.fill via `.symbolEffect(.replace)`, ⌘. stop). Rounded rect card
  (cornerRadius 22) with separator stroke + soft shadow. Streaming: `ChatStore.answering`,
  Stop via Escape or button; refusal → `Draft.restore`.
- **Draft persistence** (`Draft`): per-chat drafts keyed `UUID?` (nil = new chat), autosaved
  to `Drafts.plist` 1 s after last change, restored on launch with thumbnails; images
  downscaled ≤2048 px, PNG-if-alpha else JPEG 0.9; PDFs kept with name/pages.
- **Context counting** (`ChatContext`): 300 ms debounce, `/v1/chat/completions/count_tokens`;
  `ContextUsage{input, limit}` with `allowance = min(4096, limit/8)`, levels normal/tight/full,
  ring + send gating.
- **Titles**: `ChatStore.firstLine` (first line ≤80 chars) until model generates ≤6-word
  title via `ChatClient.title` (background priority, temp 0.2, max_tokens 32).

## Server management UI

- **Server screen** (`ServerView`, column width 640, `GroupedPage`):
  - `ActivitySection` (when ready): `ActivityFigures` — 5 `Figure`s (Answering tok/s,
    Reading prompts tok/s, To first token, Context limit, Memory) + `RequestLog`
    (DisclosureRow "Requests" with totals; open → 180 pt scroll of `RequestRow` lines:
    time, spinner/Reading %/Answering tokens, or Done facts "tok/s · first Xs · N in ·
    cached"; latest 1000).
  - Notice section: key problem, server failure (with `Remedy` action button, e.g.
    "Start with 24 GB", "Start with Auto Context", "Start Without Projector/Draft",
    "Remove from List"; dismiss + Show Log), `WarmupRow` (steps_done of steps progress),
    installer failure rows, `FinishedRow`, awaiting-vision rows, `DownloadRow`
    (progress + ETA + Cancel; no cancel during removal).
  - "Models on This Mac": `ModelRow` per `InstalledModel` (name, id · size ·
    projector/draft details, phase text "Up next"/"Stopping…", checkmark for selected,
    hover menu: Check for Updates, Copy Model ID, Delete…; for local: Choose Vision
    Projector/Draft, Show in Finder, Remove from List; delete confirmationDialog).
  - "Available to Download": `SuggestedRow` per `Catalog.Variant` (Recommended tag,
    about text, size GB, Download button; recommended `.borderedProminent`).
  - Footer: "Download Another Model…" (sheet) + "Add Model from This Mac…" (NSOpenPanel).
  - Welcome header when no models ("Welcome to Splash", cached-model scan).
- **ControlBar** (safeAreaInset bottom, `.bar` background): `StatusMark` + model name
  (.headline) + detail line (step with elapsed seconds via TimelineView, or
  "Running · Port 8000" + `CopyButton`, or status phrase) + actions: Start/Try Again
  (.borderedProminent), Cancel (500 ms arming), Stop, Switch to X, Coding Agents popup
  (`AgentsPopup` → Claude Code, Codex, OpenCode, Hermes, Pi + Choose Folder… +
  Copy API Address), Restart to Apply (when optionsChanged), Open Chat.
- **Server state** (`Server.swift`): `Phase { stopped, starting, ready, stopping, failed(String) }`,
  `Step { starting, loading, warming }`, `Serving { running, sleeping, recovering }`,
  `Activity`, `Reasoning`, `Limits{request_bytes, images, image_bytes, pdf_bytes, pdf_pages}`,
  `LanesCost`, `requests: [ServedRequest]`. Polls serve-record every 500 ms while starting,
  `/status` every 2 s (10 s when window+panel closed). Starts
  `splash serve --model X --port N --offline …` via `ChildRecord` (SIGINT stop, killAfter).
  Failure wording in `Server.problem` (memory_budget, context_budget, host_memory, port
  taken, upgrade, install, model, configuration→refusedOption).
- **Errors to user**: NoticeRow with multicolor warning glyph, Show Log (drawer),
  Try Again / remedy, Cancel; `AppState.keyProblem` banner.

## Chat/server plumbing

- `ChatStore`: JSON file per conversation in `~/Library/Application Support/Splash/Chats/`,
  attachments folder, `Drafts.plist`; `Pending` state machine (first/later/again) so a
  refused request never mutates chats.
- `ChatClient` SSE parsing (`data:` lines, `[DONE]`, chunk fields
  `choices[].delta.{content,reasoning_content}`,
  `metrics.request_latency.stream_tokens_per_second`, `prompt_progress`,
  `usage.completion_tokens_details.reasoning_tokens`, `error`), media types,
  `context_length_exceeded` rewording.
- `Drawer`: SwiftTerm `LocalProcessTerminalView` (`TypingTerminalView` types agent command
  once line editor goes non-canonical or after 5 s), env TERM=xterm-256color, COLORTERM,
  TERM_PROGRAM=Splash; tabs; `LogText` NSViewRepresentable tail-follows log files
  (512 KiB limit, place-keeping).
- Auto-load of requested model (added in this fork): request carrying a `model` id that is
  registered but not served → server logs `Switch model · <id>` + 503 `model_not_served`
  (Retry-After 5); `Server.swift` parses the line, resolves via `ServeSettings.apiID`,
  `AppState.loadRequested` switches.

## Replica improvement candidates (UI)

1. In-app chat is WKWebView-rendered — a native SwiftUI/AttributedString markdown renderer
   (or a better web stack with theming + streaming token animations) is a clear upgrade axis.
2. No Settings scene/window: everything inline on the Server screen. A real Settings scene
   with sections would scale better.
3. Model switching requires server restart (out-of-process). In-process warm model cache or
   graceful handover would remove the 503/retry dance for chat users.
4. Single accent color + system semantics; dark mode good; opportunity: themes, font size
   control, per-chat appearance.
5. Request log is a flat 1000-line text scroll — structured request inspector (tokens, cache
   hit, draft acceptance) would be a differentiator.
6. Draft/composer already strong (attachments, PDFs, context ring, per-chat drafts); replica
   can add: regenerate/branching, message editing, prompt library, MCP/tool UI.
