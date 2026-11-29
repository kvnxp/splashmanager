# Task: Model downloads (HuggingFace & ModelScope)

## Goal
Add a Download view inside the Models sidebar section that lists models
from HuggingFace and ModelScope in two tabs, with a Settings button (top
right of the "Download" title bar) that opens a modal to configure each
provider's API key. This iteration ships the provider listings; the actual
download flow comes in a later task.

## Subtasks
- [x] 1. Go: provider keys + model listing
      New `app/splash/downloads.go`: `ModelEntry`/`DownloadKeys` types, a
      Bearer-token provider fetch helper, and `API` methods `DownloadKeys`
      and `SetDownloadKeys` (tokens persist in the `hf_token` /
      `modelscope_token` settings) plus `ListHFModels`
      (huggingface.co/api/models) and `ListModelScopeModels`
      (modelscope.cn/openapi/v1/models), both most-downloaded first, one
      page of 50. Tokens are optional: public models list without them.
- [x] 2. Regenerate the mygo bindings
      Run `bun run generate` so `src/mygo.ts` exposes the new methods and
      types; the desktop bridge (`mygo.Bind`) and the relay's /rpc dispatch
      pick them up with no registration changes.
- [x] 3. Frontend: Download view
      New `app/src/views/downloads.ts`: "Download" title with a Settings
      button on the right, HuggingFace/ModelScope tabs, and per-provider
      model rows (id, task/pipeline subline, downloads, size when the
      provider reports it). Loading and error placeholders with retry.
      Add the `.tabs`/`.tab` styles to style.css.
- [x] 4. Frontend: provider-keys modal
      The Settings button opens a modal with one field per provider
      (HuggingFace token, ModelScope token), prefilled from the stored
      tokens; Save persists both and refreshes the active tab.
- [x] 5. Sidebar entry
      Register the "Download" item in the Models group in app.ts with an
      icon; the tray navigate filter matches GROUPS, so it needs no tray
      change.
- [x] 6. Verify
      `go build ./...`, `go test ./...`, `bun run typecheck`, and
      `bun run build:web`; open the view in dev and confirm both tabs list
      models.
