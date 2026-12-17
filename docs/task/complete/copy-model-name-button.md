# Task: Copy model name in the model settings modal

## Goal
Let the user copy the model name from the model settings modal in the exact
format `/v1/models` serves — `<provider>/<modelname>` — so it can be pasted
into OpenAI-compatible clients without retyping it.

## Subtasks
- [x] 1. Add a "Copy model name" button to the modal
      In `app/src/views/models.ts`, the detail modal's General tab header row
      already has a Reveal-in-Finder button and an Open-model-page button.
      Add a third ghost button that copies the model's registry id
      (`m.id`, the same `<provider>/<modelname>` string the API server's
      `GET /v1/models` returns) to the clipboard, with the Logs view's
      textarea + execCommand fallback when the webview denies the async
      clipboard API, and a Toast on success.
- [x] 2. Verification
      Run `bun run typecheck` and `bun run build:web`; both must pass.