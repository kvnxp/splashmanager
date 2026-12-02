# Fix: custom llama.cpp runner UI and lifecycle

## Goal
Correct custom llama.cpp runner imports and prevent custom runner directories from appearing as official installed versions.

## Subtasks
- [x] 1. Exclude the custom runner namespace from the official llama.cpp installed-versions list.
- [x] 2. Close and reset the add-runner modal after a successful import; disable duplicate submissions while importing.
- [x] 3. Preserve accurate custom runner version, source, size, and executable metadata after refresh.
- [x] 4. Clear per-model runner overrides and the general custom default when a runner is removed.
- [x] 5. Add lifecycle tests and run Go tests plus the frontend build.
