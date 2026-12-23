# Task: Downloads panel UI/UX overhaul

## Goal
The floating downloads panel (titlebar button, next to the bell) is
hard to read while a model downloads: the long repo name overflows
its flex row and the letters overlap the size/speed text. Rebuild the
job rows as organized cards — truncated name with tooltip, status
badge, percent, a full-width progress bar, a meta line
(size · speed · ETA · files), the current file, and an actions row —
shared by the panel and the Download view. The same panel also lists
engine installs/updates (Splash, mlx-serve, llama.cpp) with their
progress and Cancel, and the titlebar badge counts busy engine
installs too, so every transfer in the app is visible in one place.

## Subtasks
- [x] 1. Rebuild download job rows
      `jobsSection` in `app/src/views/downloads.ts`: new `.dl-row`
      structure (head with truncated `.dl-name` + badge + percent,
      native `<progress class="dl-progress">` determinate from the
      byte share — indeterminate while queued with no known total,
      pinned 100% when done — meta line, current-file line, error
      line, actions row only when there are actions).
- [x] 2. Unify engine downloads in the panel
      `engineInstallsSection` in downloads.ts (busy/failed installs
      per kind, determinate while downloading, indeterminate while
      installing, Cancel via `cancelEngineInstallFor`); `app.ts`
      polls status+progress for the three kinds with the jobs poll,
      renders the section in the panel, and counts busy installs in
      the downloads badge.
- [x] 3. Styles
      `.dl-*` classes in `style.css` (row card, head, name ellipsis,
      progress styling incl. indeterminate, meta, actions, error)
      and ellipsis truncation on `.model-name` so long names never
      overlap siblings again.
- [x] 4. Verify and ship
      Bump placeholder 1.11.0 → 1.12.0 (tenths rule), typecheck +
      web build, commit and push `dev`.
