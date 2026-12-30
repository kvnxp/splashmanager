# Fix: update check disagrees with the update modal (false "update available")

## Goal
Models downloaded outside the app have `revision=''` in the registry.
`CheckModelUpdates` treated empty as "update available" and showed
the Update button, but the confirmation modal resolves the real
local revision (`resolveLocalRevision`) and reported "Already at the
latest revision" — verified live on
`peculiar-ragdoll/Cyber-Tiel-Coder-35B-A3B-MLX-oQ4e-MTP`: the folder
matches HF HEAD `5193d192…` exactly while the registry row has
`revision=''` with `update_available=1`. The check now resolves the
local revision the same way the modal does and stamps it
(`SetModelRevisionProvider`) when the folder provably matches HEAD,
so both agree and later checks stay cheap. Unresolvable folders keep
today's conservative "available" verdict.

## Subtasks
- [x] 1. Resolve + stamp in `CheckModelUpdates`
      `app/splash/downloads.go`: when the recorded revision is empty
      (HF), resolve via `resolveLocalRevision`; on success stamp
      provider+revision and compare against it. Test: matching folder
      → not available + stamped; mismatching folder → still available.
- [x] 2. Verify and ship
      `go build ./...`, `go vet ./...`, `go test ./...`; commit and
      push `dev` (version stays 1.34.0, already bumped this cycle and
      unreleased).
