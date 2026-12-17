# Task: Disable API key without deleting it

## Goal
Allow the user to disable API key authentication without deleting the stored
key. When disabled, the API doesn't require the Bearer token, but the key
remains stored for re-enabling later.

## Subtasks
- [x] 1. Backend: add `api_key_disabled` setting and respect it
      - In `app/apiserver/server.go` `Config()`: read `api_key_disabled`;
        if "1", return empty APIKey so auth is off.
      - In `app/splash/routerctl.go` `State()`: same logic for the router.
      - In `app/splash/client.go`: add `SetAPIKeyDisabled(disabled bool)`
        that writes the setting and restarts the relay/router.
- [x] 2. Frontend: add disable toggle in the API section
      In `app/src/views/settings.ts` `apiSection()`: add a checkbox or
      toggle next to the key input. When checked, the key is stored but
      not required. Call `API.setAPIKeyDisabled(true/false)` on change.
- [x] 3. Bindings: regenerate mygo.ts
      Run `mygo generate` in `app/` to update the TypeScript bindings for
      the new `SetAPIKeyDisabled` method.
- [x] 4. Verification
      `bun run typecheck` and `bun run build:web` must pass.