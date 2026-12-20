# Fix: web UI API key login modal does not appear

## Goal
The browser login prompt (overlay) does not appear on a protected relay in the
user's current setup, even though the server returns `{"required":true}`.
Investigate and fix why the prompt never renders so the key can be entered.

## Subtasks
- [x] 1. Confirm the modal still does not render after the source fixes,
        reinstalling the rebuilt binary and doing a hard browser refresh
        (Cmd+Shift+R). Report exact behavior.
        Result (user-confirmed 2026-12-20): "ya funciona" — the login
        prompt now renders and stays in the browser. Verified manually
        after reinstall + hard refresh.

### Root causes fixed this session
- **Modal removed by concurrent 401s (THE reason the modal never stays):**
  `ensureLogin()` removed every existing overlay on *every* call, but only
  created a new one the first time (`loginPromise` guard). On load the browser
  fires many `/rpc` calls at once, all returning 401; the 2nd+ concurrent call
  removed the modal that the 1st call had rendered and never recreated it. So
  only 401 errors remain. Fixed in `shim.ts` `ensureLogin()` by returning early
  when `loginPromise` exists, so overlays are cleared only when a fresh login
  actually starts. Binary rebuilt 16:58 with this fix (order verified:
  `if (loginPromise)` before the `forEach(el => el.remove())`).
- The binary was already rebuilt at 16:52 embedding:
  - `API.APIConfig` RPC method name fixed (stale `API.ApiConfig` typo gone).
  - Overlay present (`data-sm-api-key-login` x2); render path hardened: overlay
    raised to `z-index:10001` (above the update panel 10000) and a
    `document.body` existence guard added.
  - `/shim.js` and the HTML entrypoint now sent with `Cache-Control: no-store`
    (`apiserver/webui.go::webStatic`) so a browser can never serve a stale
    shim/page cached from before the overlay existed.

### Reproduction / verification
- Reinstall/reopen the rebuilt binary (quit the old one still bound to :8080).
- In the remote browser do a full hard refresh (Cmd+Shift+R) to bypass any
  cached shim or page.
- Open DevTools > Network: confirm `/shim.js` is fetched fresh and `/auth`
  returns `{"required":true}`. The prompt should render and STAY.
- If the prompt still disappears on its own, check for JS errors in the console
  or a CSS rule hiding `div[data-sm-api-key-login]`.
- Verified: user confirmed the prompt now renders and stays ("ya funciona").
