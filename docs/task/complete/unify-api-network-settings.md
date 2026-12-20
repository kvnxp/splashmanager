# Task: Unify API and Network settings sections

## Goal
Settings currently splits the app's API surface across two sections:
API (port, API key, disable-auth, save) and Network (API URLs panel:
loopback + added interfaces with copy/remove/add). The port row even
points at the Network section for network access. Merge them into one
API section with two stacked cards: access controls first, then the API
URLs/interfaces panel. One sidebar entry ("API"); "Network" disappears
from the sidebar, the header tab list and the SettingsSection union.
No backend/RPC changes — same API calls (apiConfig, setAPIKey,
setAPIKeyDisabled, setAPIPort, addedInterfaces, removeInterface,
addInterfaceModal).

Layout (user-confirmed): API section = access card (Port, API key,
Disable auth, Apply/Save) + URLs card (API URLs heading, listeners).
Cross-references updated: the Port description no longer sends the user
to a Network section; the interface row no longer says "Set an API key
in the API section first" (same section now).

## Subtasks
- [x] 1. settings.ts: merge networkSection's URLs panel into apiSection
      below the access card (shared port from the one apiConfig read;
      listeners render/copy/remove/add unchanged); delete networkSection;
      update SettingsSection to "General" | "API" | "Engine", SECTIONS
      and the SettingsView dispatch. Update the two cross-section texts.
      Files: app/src/views/settings.ts.
- [x] 2. app.ts: remove the Network entry from SETTINGS_CHILDREN.
      Files: app/src/app.ts.
- [x] 3. Verify: `bun run typecheck`, `bun run build:web`; check off;
      move this file to docs/task/complete/; commit + push.
      Result: both pass; no "Network" references remain except the
      historical comment at the old networkSection site.
