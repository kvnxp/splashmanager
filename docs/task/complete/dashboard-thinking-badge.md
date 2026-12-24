# Task: Dashboard thinking (reasoning effort) indicator

## Goal
In the Dashboard live request rows (real-time metrics banner), show
the request's reasoning effort as `thinking: <level>` (low, high,
xhigh, …) when the request is reasoning, and show nothing when it
is not. The level is what the engine actually receives: the client
request's effort after profile injection (observed by the router),
falling back to the Splash server default from `/status` when the
engine was launched with `--reasoning-effort`.

## Subtasks
- [x] 1. Plumb effort fields end-to-end
      Add `reasoning_effort` to the Splash `Status` struct; parse
      the effective effort from the final request body in the
      router (`reasoning_effort`, `reasoning.effort`,
      `output_config.effort`, Anthropic `thinking`, and
      `chat_template_kwargs`); carry it on the in-flight request
      ring records (`effort`, `none`/absent = no thinking) and
      through `RequestRecord` to the UI types.
- [x] 2. Render the badge in live request rows
      Dashboard polls the request ring, pairs in-flight records
      with active requests, and renders `thinking: <level>`
      next to the phase badge only when reasoning is on (server
      default from `/status` wins when set). Same indicator on
      the single-row llama.cpp/mlx-serve live rows when exactly
      one request is in flight.
- [x] 3. Verify
      Go vet/tests, TypeScript typecheck and web build pass;
      effort parsing covered by focused tests.
