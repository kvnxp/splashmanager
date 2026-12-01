# Task: restart-required flow for per-model serve options

## Goal
Serve options are load-time parameters. Use cases:
- Model unloaded: a change auto-saves silently (applies on the next load).
- Model loaded (starting/ready): a change shows a yellow "!" flag next to
  the field, accumulates in a sticky footer Save button; pressing Save
  opens a dialog — restart now (unload+load) or save and apply on the
  next load.

## Subtasks
- [x] 1. Dirty tracking in the model modal: baseline per field, "!" warn
      flags per changed field, serving check
      (`app/src/views/models.ts`).
- [x] 2. Sticky footer with Save; restart-required dialog with
      "Save & restart" / "Save only"; the draft picker joins the flow.
- [x] 3. Verify (build, tests, tsc) and move the task file to
      `docs/task/complete/`.
