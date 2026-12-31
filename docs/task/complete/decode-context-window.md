# Task: decode rows show context-window occupancy

## Goal
During decode the dashboard shows only generated tokens (and
generated/max_new when the client sent max_tokens). The user wants
the context view: generated · current window (prompt + generated)
· max window — the prefill total is already known, so the decoder
row can show window usage at a glance. Applies where the data
exists: Splash (prompt_tokens + generated_tokens +
capabilities.max_context_tokens) and llama.cpp (prompt total
tracked in the log parser + slot n_ctx). MLX-serve has no
per-request data and stays unchanged.

## Subtasks
- [x] 1. Backend: LlamaRequest gains PromptTokens (from the
      prefill log line: tokens/progress), retained through decode,
      reset when the request finishes; regenerate TS bindings.
- [x] 2. Dashboard Splash rows: decode stats add
      `ctx current / max` (prompt+generated / max_context_tokens)
      and the bar tracks window occupancy when the max is known.
- [x] 3. Dashboard llama.cpp decode row: same ctx readout
      (prompt_tokens + generated / processing slot n_ctx), bar by
      occupancy when known.
- [x] 4. Verify (go test + typecheck + build:web), bump
      placeholder, commit, push dev.
