# Task: Engine changelog links in update notifications and engine settings

## Goal

When SplashManager notifies the user that a new engine version is available,
and when the user browses already-installed engines in Settings → Engine,
there must be a way to read that engine's release notes (its changelog)
before deciding whether to install. Today the update card only offers
Dismiss / Install now, with no way to see what changed, and the installed
engine rows only offer Use / Remove with no link to the release page.

The changelog for a web-installed engine lives on its GitHub release page,
so each view gets a "View changelog" button that opens
`https://github.com/<owner>/<repo>/releases/tag/<version>` in the browser
via the existing `API.openURL` binding. No release-notes text is fetched
or stored anywhere — the URL is derived from the engine kind + version,
which is all the data the UI already has.

Use cases covered:

1. Engine update notification cards (`app/src/app.ts`, floating panel
   rendered by `renderUpdateList`): each pending update card gains a
   "View changelog" button that opens the GitHub release page of the
   _latest_ (pending) version, so the user can read what's new before
   clicking Install now. The card stays after opening the link (reading
   the notes must not dismiss the update offer), mirroring the existing
   "Open ↗" behaviour on failed model downloads.
2. Engine settings page (`app/src/views/settings.ts`), per installed
   engine row across all three engine cards (Splash, MLX-serve,
   llama.cpp): each installed-version row gains a "View changelog"
   button that opens the GitHub release page of that installed version,
   visible whenever the engine has at least one installed version (the
   rows only render in that case, so the button is inherently gated).
   User-imported custom llama.cpp runners have no upstream release page,
   so they get no button.

## Subtasks

- [x] 1. Add a shared `engineChangelogURL` helper in the frontend
      Create the kind→GitHub repo mapping in TypeScript (the Go constants
      live in `app/splash/engines.go:39-49` and are not exposed to TS):
      splash → `paperniuk/splash`, mlx-serve → `ddalcu/mlx-serve`,
      llama-cpp → `ggml-org/llama.cpp`; helper returns
      `https://github.com/<repo>/releases/tag/<version>` (version taken
      as-is, no encoding — versions are directory/tag names already used
      to build download URLs in Go). Prefer a shared module so both the
      app shell (`app.ts`) and the settings view can import it without
      duplication (e.g. a small `app/src/engine-changelog.ts`, or extend
      an existing shared spot if one fits better). Verify the helper
      against the three Go repo constants.
- [x] 2. Add "View changelog" button to engine update notification cards
      File: `app/src/app.ts`, `renderUpdateList` (card HTML ~:308-321,
      handlers ~:322-349). Add a third button in the card action row
      (alongside Dismiss / Install now) labelled "View changelog" that
      calls `API.openURL(engineChangelogURL(kind, latest))` and surfaces
      failures with the existing `alert(String(e))` pattern. The button
      must NOT dismiss the card or mark the update as seen — the pending
      update stays in `pendingByKey` so the user can still install after
      reading. Keep the existing button styling (`btn btn-ghost` /
      `btn btn-primary` classes already used in the card).
- [x] 3. Add "View changelog" button to installed engine rows in Settings
      File: `app/src/views/settings.ts`. In each installed-versions list —
      Splash `enginesCardRows` (~:336-375), MLX-serve card versions
      (~:461-480), llama.cpp card INSTALLED VERSIONS (~:687-706) — add a
      "View changelog" button next to the existing row controls
      (Badge/Use/Remove) that opens
      `API.openURL(engineChangelogURL(kind, e.version))` for that row's
      installed version; `alert(String(e))` on failure, matching the
      neighbouring handlers. Rows already render only when the engine
      has installed versions, which satisfies the "only when models are
      installed" condition. Do NOT add the button to custom llama.cpp
      runner rows (no upstream release page exists) or to the
      no-engine empty states.
- [x] 4. Verify build, typecheck and tests
      Run `bun run typecheck` (or `tsc --noEmit`) in `app/` and the Go
      test suite for `app/splash` (`go test ./...` from `app/` or the
      targeted engine tests) to confirm nothing broke. Frontend has no
      test suite; manual sanity check of the three changelog URLs
      (splash/mlx-serve/llama-cpp tag URLs resolve to the right repos)
      is acceptable evidence alongside typecheck.
