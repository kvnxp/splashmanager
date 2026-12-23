# Fix: Unload button does nothing for mlx-serve (limit 1)

## Goal
The in-app Unload button appears dead for mlx-serve while the systray
"Unload model" works. Cause: `doUnload` in `app/src/views/models.ts`
branches on the resident-model limit — with limit > 1 it frees the
resident model, but the limit ≤ 1 branch called `doUnload(m)`
recursively instead of `API.unloadModel()`. With the default limit
(1, unset in launch options) every Models-row / model-settings Unload
click looped forever awaiting `launchOptions` and never reached the
backend — while the systray calls `svc.API().UnloadModel()` directly,
which is why it worked. Fix the branch to call `API.unloadModel()`
(the full process unload the comment on `unloadResidentModel`
describes for limit 1), bump the dev placeholder 1.10.0 → 1.11.0
(tenths rule), verify typecheck + web build, commit and push `dev`.

## Subtasks
- [x] 1. Fix the recursive branch in `doUnload`
      `app/src/views/models.ts`: limit ≤ 1 (and the non-mlx-serve path)
      call `API.unloadModel()` directly; no self-recursion remains.
- [x] 2. Bump dev placeholder and verify
      `app/mygo.config.ts` + `README.md` 1.10.0 → 1.11.0; run
      typecheck and web build; grep that no recursive call remains.
- [x] 3. Commit and push
      Commit the fix + this file on `dev` and push.
