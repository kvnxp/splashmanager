# Project Rules

## Language
- All documentation and code must be written in English.

## Documentation Location
- All project documentation lives in `./docs`:
  - `./docs/architecture.md` — project architecture.
  - `./docs/structure.md` — project structure.
  - Do not create documentation files anywhere else.

## Task Workflow
When a request/petition is received, first evaluate whether it is a **Main Task** or a **Subtask**.

### Main Task
- A Main Task is a root task that contains multiple subtasks.
- Register it as a file at `./docs/task/<task-name>.md`.
- The file must contain:
  - The **goal** of the Main Task.
  - Its **subtasks** as a TODO checklist, each with a detailed description.

Example format:

```markdown
# Task: <Main Task name>

## Goal
<What this main task achieves and why>

## Subtasks
- [ ] 1. <Subtask title>
      <Detailed description of what must be done, files affected, expected result>
- [ ] 2. <Subtask title>
      <Detailed description>
```

- All subtasks must be implemented following the TODO list, in order, and each item must be checked off (`[x]`) when completed.

### Completion
- When a Main Task and **all** of its subtasks are complete, move its file to `./docs/task/complete/`.
- Create `./docs/task/complete/` if it does not exist.

### Fixes
- Fixes to completed tasks are registered as a task list at `./docs/fix/<fix-name>.md` with the same TODO format.
- When all fix subtasks are complete, move its file to `./docs/fix/complete/`.
- Create `./docs/fix/complete/` if it does not exist.

### Subtask
- A Subtask is work that belongs to an existing Main Task: update its file (check the item, add details if the scope changed) instead of creating a new task file.
- Only a request that does not belong to any existing Main Task file becomes a new Main Task file.

## Verification Before Completion
- Before ending or marking a task complete, verify that the code is right: build, typecheck/lint, and run tests if available.
- Only then should the task file be moved to `./docs/task/complete/` (or `./docs/fix/complete/`).

## Deploy / Version Bumps
- The agent owns deploy versioning: bump the placeholder on pushes to `dev` without being asked.
- Small changes and fixes: bump the tenths digit (minor in `X.Y.Z`, patch resets) — e.g. `0.1.1` → `0.2.0`.
- Large changes: bump the integer (major, minor and patch reset) — e.g. `0.2.0` → `1.0.0`.
- Bump both places together: `version:` in `app/mygo.config.ts` and its mention in `README.md`.
- Releases stay tag-driven per `./docs/release.md` (the tag on `main` matches the placeholder at cut time); do not merge to `main` or tag unless asked.
- Release builds run locally on this Mac (arm64) and are uploaded from here — not on GitHub hosted runners, whose macOS pools left the Release job queued with zero steps. Build at the tagged commit, package, publish via the GitHub API, cancel any queued Release run, and verify by download; see "Build and publish locally" in `./docs/release.md`. The `release.yml` workflow remains only as a manual fallback.