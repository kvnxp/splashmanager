# Task: Model profiles (generation presets)

## Goal
Named profiles ("presets") that stipulate the generation parameters a model
works with — reasoning effort, temperature, top-p, etc. Managed in a new
sidebar section (Models → Profiles); each model can be assigned a profile in
its detail modal, or fall back to a general default profile. Since the engine
accepts no generation flags (verified against the real binary's usage
string), profiles are applied by the embedded relay: it injects the
profile's fields into every API request for that model when the client omits
them.

## Design decisions
- Profile fields (per-request, from docs/model-parameters.md request fields):
  temperature [0,2] · top_p (0,1] · top_k (≥-1, 0=all) · min_p [0,1] ·
  presence_penalty [-2,2] · frequency_penalty [-2,2] · repetition_penalty (>0) ·
  seed (-1 random) · reasoning_effort (none|minimal|low|medium|high|xhigh|max).
  Empty field = omit (engine/client default applies). Out of scope v1:
  stop, ignore_eos, priority, response_format, cache_salt, timeout.
- Storage: SQLite table `profiles` (id TEXT PK, name TEXT, fields JSON).
  Assignment: settings KV `model_profiles` JSON map {modelID: profileID};
  general default: setting `default_profile` (profileID, empty = none).
- Injection: relay buffers JSON POST bodies to /v1/chat/completions,
  /v1/completions, /v1/messages, fills ONLY fields the client omitted from
  the profile resolved by request.model (assignment → default profile → none),
  re-marshals, updates Content-Length, forwards. Streaming (SSE) responses
  untouched. reasoning_effort only injected on OpenAI paths (Anthropic
  /v1/messages uses its own thinking dialect — v2).
- Validation on save (Go side): numeric ranges per the table above; name
  required, non-empty.

## Subtasks
- [x] 1. store: `profiles` table + CRUD (Profiles/SaveProfile/DeleteProfile/
      ProfileByID), assignments KV (ModelProfiles/SetModelProfile), default
      profile setting (DefaultProfile/SetDefaultProfile)
- [x] 2. client.go: bound methods for all of the above (mygo.Bind)
- [x] 3. apiserver: request-body profile injection (JSON dialects, omit-if-set,
      Content-Length fix, streaming-safe, log line when a profile applies)
- [x] 4. UI: sidebar "Models" group gains "Profiles" item; ProfilesView —
      profile cards (name, field chips, assigned models), editor modal
      (name + field rows, empty = omit), New/Edit/Duplicate/Delete, and a
      "Default profile" selector in the view header
- [x] 5. Model detail modal: "Profile" row — dropdown (Default profile /
      None / profiles…), assignment saved with the modal, plus a shortcut
      to manage profiles
- [x] 6. Build + verify + docs (architecture.md relay section)
