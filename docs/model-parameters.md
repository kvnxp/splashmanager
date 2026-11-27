# Splash — Model Parameters Reference

Everything a replica needs to expose or configure per model and per serve.

## Serve options (`server/serve_options.py`)

`ServeOption` = flag, help-group, argparse kwargs, optional env default, optional
`EngineArgument` (forwarded to `splash serve-native`), optional `needs` gate
(model-family facts: `experts`, `recurrent_state`, `ple_table`, `sparse_kv`,
`dense_ffn`, `vision`, `reasoning_switch`).

### Network / server
| Flag | Default | Notes |
|---|---|---|
| `--model OWNER/REPO[:VARIANT]` | — | HF id; VARIANT names GGUF (e.g. `UD-Q4_K_M`) |
| `--host` / `--port` | `127.0.0.1` / `8000` | or `unix:PATH` |
| `--allowed-host`, `--allowed-origin` | — | repeatable; `*` = any |
| `--api-key` | env `SPLASH_API_KEY` | bearer / `x-api-key`; waived for chat page, /health, /ready |
| `--no-webui` | off | disables built-in chat page |
| `--served-model-name` (+`--announce-served-name`) | — | aliases |
| `--registered-models JSON_ARRAY` | — | app's model ids (HF or `local/name`) |

### Memory / context (engine)
| Flag | Default | Meaning |
|---|---|---|
| `--max-memory` | auto | Metal memory budget (e.g. `28G`); required |
| `--max-context` | auto | ≤ 1,010,000 (K/M suffixes); YaRN beyond native window; engine refuses unservable |
| `--ple-memory` | auto/off | PLE n-gram table RAM (Qwen3.8-Flash-Next) |
| `--expert-memory` | auto/off | MoE routed-expert streaming store |
| `--sparse-kv-memory` | auto | block-sparse KV RAM cache |
| `--kv-format` | `int8` | int8 \| bf16 |
| `--state-format` | `fp32` | fp32 \| bf16 (recurrent/linear-attention state) |
| `--cached-states` | `int8` | int8 \| exact |
| `--idle-release` | 10m | free weights while idle (off/s/m/h) |

### SSD cache
`--max-cache-disk` (auto = ¼ free ≥10G floor, cap 32G; or size/0), `--max-cache-disk-writes`,
`--persistent-cache`, `--cache-dir` (default `~/Library/Caches/Splash/prefix-cache`).

### Requests / scheduling
| Flag | Default | Meaning |
|---|---|---|
| `--max-request-size` | 128M | body cap |
| `--max-image-pixels` | — | vision patches = pixels/256 |
| `--request-timeout` | none | → 504 |
| `--queue-size` | 32 | 503 over |
| `--max-concurrent-requests` | 4 | 1–8 = engine lanes |
| `--decode-share` | 0.5 | decode/prefill split |
| `--contended-prefill-rows` | 256 (M1/M2) | power-of-2 in [64, 2048] |
| `--prefill-mode` / `--prefill-bound-ms` / `--prefill-bound-scope` | bounded / 2000 / buffer | display-stall aborts halve the bound (floor 500), auto-switch scope |
| `--disable-ane`, `--recalibrate-ane`, `--ane-ffn-share`, `--ane-ffn-minimum-rows` | — | Neural Engine FFN prefill |
| `--activations` | auto | auto = INT8 where GPU multiplies fast (M5+), else bf16 |
| `--verify-rows` | auto | speculative verify granularity |
| `--allow-idle-sleep` | off | engine idle sleep |

### Reasoning / templating
`--reasoning-effort`, `--default-reasoning-effort` (mutually exclusive),
`--thinking-token-budget`, `--thinking-end-text` (≤64 tokens, must end with think_close),
`--chat-template-file`.

Cross-checks in `check_serve_arguments` (announce⇒served-name, persistent-cache⇒cache-disk≠0,
ane-ffn-minimum-rows⇒ane-ffn-share, etc.).

## Per-request sampling fields (`server/request_fields.py`)

| Field | Default | Range | Note |
|---|---|---|---|
| `temperature` | 1.0 | [0,2] | <0.01 clamped to 0.01 (vLLM-like) |
| `top_p` | 1.0 | (0,1] | |
| `top_k` | 0 | keep all; -1 disabled | |
| `presence_penalty` | 0 | [-2,2] | |
| `frequency_penalty` | 0 | [-2,2] | |
| `repetition_penalty` | 1.0 | >0 | |
| `min_p` | 0 | [0,1] | |

Family published defaults (when request omits): Qwen/Flint `1.0 / 0.95 / 20`;
Inkling-2 `1.0 / 1.0 / 0`. Server-level `--sampling-default NAME=VALUE` overrides.

Also per request: `seed` (64-bit, -1 random), `stop` (≤4 strings), `ignore_eos`,
`priority` (foreground/normal/background), `cache_salt` (blake2b 128-bit), `timeout`,
`response_format` (JSON schema), tools (`tool_choice`, parallel_tool_calls, strict schemas),
reasoning effort precedence:
`chat_template_kwargs.enable_thinking` > `reasoning_effort` > `chat_template_kwargs.reasoning_effort`
> server default > template. Efforts: `none, minimal, low, medium, high, xhigh, max`.

## Model families (`install/families.py`)

| Family | Shape | Extras | Draft model | Vision |
|---|---|---|---|---|
| Qwen3.8-27B | dense, 64 layers | — | `incoai/Qwen3.8-27B-DFlash2` | QwenImages |
| Qwen3.6-35B-A3B | MoE (A3B active) | — | `…35B-A3B-DFlash2` | QwenImages |
| Qwen3.5-122B-A10B | big MoE | Ornith-1.5 fine-tune same family | `…122B-DFlash2` | QwenImages |
| Qwen3.8-Flash-Next | GDN/linear-attention | PLE n-gram, block-sparse KV, recurrent state | `…Flash-Next-DFlash2` | QwenImages |
| Flint | GLM-style all-attention | sliding windows, attention sinks, sigmoid/softmax MoE gate | `Flint-DFlash2` | none |
| Inkling-2-Mini | Inkling2Loop format | model opens own messages, JSON tool calls, 20-px patch budget | `…Mini-DFlash2` | InklingImages (BF16/F32/F16/Q8_0 projectors) |

Family dims: Qwen3.6-MoE layers 40/48, experts 256, top-k 8, expert intermediate 512/1024;
Qwen3.8 dense 64 layers; Qwen3.8-Flash-Next 48 layers, experts 512, top-k 10, expert
intermediate 640; native context 262,144 for all (YaRN → 1,010,000 max); GDN convolution
taps 4.

## Quantization formats (`runtime/metal/abi/QuantFormat.h`)

46 formats (`GGUF_FMT_COUNT 46u`), each `{ggml_type, block_elements, block_bytes,
plane0_bytes, plane1_bytes, meta_bytes, meta_groups, name}`. Plane tile = 64 rows.

- **GGUF**: Q4_K, IQ4XS, IQ4NL, Q5_K, Q6_K, Q3_K, Q8_0, IQ3S, Q2_K, IQ3XXS, IQ2XXS,
  IQ2XS, IQ2S, IQ1S, IQ1M, Q4_0, Q4_1, MXFP4, PQ2_0, Q5_0, Q5_1, Q2_0, BF16, F16;
  llama.cpp NVFP4 (256- and 64-element).
- **MLX affine** `AF<b>G<g>` for b∈{2,3,4,5,6,8}, g∈{32,64,128} (18): codes packed like
  the same-width GGUF, meta = bf16 s,z.
- **NVIDIA**: NVFP4 (E2M1 + E4M3/16 + FP32 group per 256), FP8 (E4M3 + FP32 g per 256),
  MXFP8 (E4M3 + E8M0 per 32).
- Special routing: `quant_register_format` (all but F16 → Apple9 register tile),
  `quant_prefill_int8_format` = {AF4G64, AF5G64, Q8_0}, `quant_moe_int8_format` =
  {AF4G64, AF5G64}, `quant_decode_int8_format` = PQ2_0 (rotated int8).
- MLX checkpoints converted at load; GGUF blocks kept as stored. Quant choice = which
  GGUF variant the HF repo provides (`owner/repo:UD-Q4_K_M`) — not a serve flag.

## Engine execution geometry (`runtime/metal/abi/ExecutionGeometry.h`, `Gguf.h`)

- `SPLASH_MAXIMUM_CONTEXT_TOKENS 1048576`, `SPLASH_MAXIMUM_BATCH_WIDTH 8`,
  `SPLASH_DEFAULT_LANES 4`, `SPLASH_PREFILL_TOKEN_BUDGET 2048`, KV page 32 tokens,
  RMS ε 1e-6.
- Staged decode tile: `GGUF_ROW_GROUP_ROWS 64`, `GGUF_STAGED_ROWS 128`,
  `GGUF_STAGED_COLUMNS 32`, `GGUF_STAGED_STEP 32`, threads 128.
- Prefill tile: rows 128 × threads 128, step 64; int8 prefill: group 64, rows 32, walk 16.
- Apple9 register tile: 16 cols / 128 threads / Table16 bf16 activation tables (8 rows).
- Column GEMV: 2 rows / 32 cols / 8 splits / 256 threads.
- Sampling: 1024 threads × 8 groups × 16 shards. GDN scan: 128 threads, 16 state rows.
- Speculative: DFlash draft fixed geometry (32 q-heads/8 KV/128 dim), sliding window
  2048, 7-token proposals, 16 candidates, tree verify ≤16 rows.

## Replicas worth keeping (parameter-design takeaways)

1. Serve options are a strict catalog with `needs` gates per family and warnings — keeps
   UI honest; replicate the catalog-with-capabilities pattern.
2. Engine refuses unservable params (context/memory) at launch with reasons the UI maps
   to "Remedy" buttons — good failure UX contract (`serve_record`).
3. Sampling defaults live with the model family, not the server — replicate.
4. KV/state quantization as separate axes from weight quant — good design.
5. Bound prefill with display-stall feedback loop (auto-halving bound) — distinctive
   Mac-integration feature.
