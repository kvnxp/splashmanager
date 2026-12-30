# Fix: model-row update progress + badge clearing (professional UX)

## Goal
Reported: after an update download completes the Update button stays,
and the models list shows no progress (or even that an update is in
flight) during the download. Root cause: badge pruning depended on
the in-memory done job surviving in a cross-view poll snapshot, and
the in-row progress was a bare inline bar with no status text,
controls, or sizes. Rebuild on backend truth (registry revision/flag
stamped at completion) with a proper download row treatment.

## Subtasks
- [x] 1. Prune the in-memory update map from registry truth on every
      render: drop an entry when the model's stamped revision changed
      from the entry's `current_revision` (fresh HEAD at completion),
      or when a done job matches the checked revision (covers stamp
      lag). No reliance on job retention windows.
- [x] 2. Fetch downloads inside the models render (in-memory snapshot,
      same cadence as the list) instead of depending on another
      view's poll snapshot; add an exported per-job speed sampler
      (`jobSpeed`) in downloads.ts.
- [x] 3. Professional in-row progress: bottom-edge progress bar on
      the row (accent = downloading, amber = paused, sliding =
      indeterminate), pulsing status dot, label + percent +
      `done / total` sizes + live speed, and Pause/Resume/Cancel
      controls wired to the existing download APIs. Add the CSS.
- [x] 4. Update pill badge next to the model name when an update is
      available; keep the Update button (with its loading state) as
      the action.
- [x] 5. Verify (build/vet/test/typecheck/build:web), bump placeholder
      per rule, commit, push dev.
