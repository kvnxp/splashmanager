# Task: update confirmation modal with diff and changelog

## Goal
Clicking a model's Update button (after Check for updates flagged it)
opens a confirmation modal instead of jumping straight to the repo
file picker. The modal shows, in detail: the current model (repo,
current OID, downloaded date), the update (new OID, its publication
date), and what will change (added/modified/removed files with sizes
and total download size, from a tree diff of both revisions). A
Changelog tab lists the provider commits between the current and new
revisions (bounded at the current OID when recorded; recent commits
otherwise). Confirming proceeds to the existing repo file picker at
the new revision.

## Subtasks
- [x] 1. Backend `API.ModelUpdateInfo(modelID)`
      `app/splash/downloads.go`: resolve repo/current OID (recorded or
      live-resolved like `ModelDownloadInfo`), remote HEAD revision,
      HF tree diff (shared `hfTree` helper) with download bytes, and
      the commits between revisions. ModelScope degrades to
      revisions-only. Tests with a stubbed HF server (diff + bounded
      changelog, unresolved-current fallback).
- [x] 2. Frontend update modal
      `app/src/views/models.ts`: Update opens the modal (Details tab:
      current/new OID, dates, change summary + file list; Changelog
      tab: commits), confirm falls through to `openRepoDetail` at the
      new revision; fetch failure falls back to today's direct flow.
      Regenerate `src/mygo.ts` bindings.
- [x] 3. Verify and ship
      `go build ./...`, `go vet ./...`, `go test ./...`,
      `npm run typecheck`, `npm run build:web`; commit and push `dev`
      (version stays 1.34.0, already bumped this cycle and unreleased).
