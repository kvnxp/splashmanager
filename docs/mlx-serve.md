# mlx-serve

Motor de inferencia MLX para Apple Silicon. En `engine/` ahora es un
**directorio** (no un solo binario):

```
engine/mlx-serve/
├── mlx-serve          binario Mach-O arm64 (40 MB, mismo motor)
├── lib/               librerías + metabiblioteca
│   ├── libllama.dylib
│   ├── libmlx.dylib
│   ├── libmlxc.dylib
│   ├── libjaccl.dylib
│   ├── libsharpyuv.dylib
│   ├── libwebp.dylib
│   └── mlx.metallib
├── LICENSE / LICENSE-APACHE-2.0 / NOTICE
```

Sus dependencias dinámicas van en `engine/mlx-serve/lib/`. Se ejecuta desde
ese directorio:

```sh
cd engine/mlx-serve
DYLD_LIBRARY_PATH="$PWD/lib" ./mlx-serve --help
```

> Nota: el primer `--help` imprime `[mem] MLX buffer-pool cap 2048 MB (was 31129 MB)`
> en stderr; es informativo, no un error.

## Subcomandos

| Comando | Descripción |
|---|---|
| `run <model>` | Descarga si hace falta, sirve el modelo y chatea en la misma terminal. Nombres cortos ("gemma4", "qwen3.6:27b") o `org/repo` de HuggingFace. |
| `pull <model>` | Descarga un modelo en `~/.mlx-serve/models`. |
| `list` | Muestra los modelos descargados. |
| `serve` | Inicia el servidor sobre `~/.mlx-serve/models`; cada modelo descargado carga bajo demanda por nombre. |
| `worker` | Presta este Mac a un host `--dist`: `--coordinator <ip:port> --device <rdma_enX> [--rank k --size n]`. |
| `dist-probe` | Mide el enlace RDMA: `--rank 0|1 --coordinator <ip:port> --device <rdma_enX> [--soak N]`. |
| `launch <agent>` | Configura y lanza un CLI de codificación contra el servidor local (claude, pi, omp, opencode, codex, hermes, aider, zcode). |
| `plugin new\|check\|fixture\|install` | Plugins externos (dylibs construidos con el plugin kit). |

## Parámetros del servidor

### Conexión y servidor
| Parámetro | Valor por defecto | Descripción |
|---|---|---|
| `--serve` | (default salvo `--prompt`) | Inicia el modo servidor HTTP. |
| `--host <ip>` | `0.0.0.0` | Dirección de enlace (una versión futura pondrá `127.0.0.1`). |
| `--port <n>` | `11234` | Puerto de enlace. |
| `--model <dir>` | — | Ruta a un directorio de modelo MLX. |
| `--model-dir <dir>` | `~/.mlx-serve/models` | Directorio(s) de modelos MLX a descubrir al arranque. REPETIBLE (hasta 8). |
| `--api-key <token>` | ninguno | Exige esta clave en toda petición (OpenAI/Anthropic/Ollama + índice + métricas). Acepta `Bearer`, `x-api-key`, HTTP Basic o `?api_key=`. `/health` queda abierto. |
| `--api-key-strict` | off | Exige la clave también desde loopback. |
| `--api-key-env <VAR>` | — | Lee la clave de la variable de entorno `VAR`. |
| `--lan-share <all\|id,...>` | off | Comparte modelos por la red local vía Bonjour. |
| `--lan-discover` | off | Descubre modelos compartidos por otros hosts mlx-serve en la LAN. |
| `--lan-name <name>` | hostname | Nombre de la instancia Bonjour para `--lan-share`. |
| `--metrics` | off | Métricas Prometheus en `GET /metrics`, `/metrics.json` y panel en la página índice. |
| `--log-level <lvl>` | `info` | `error`, `warn`, `info`, `debug`. |
| `--log-file <path>` | `~/.mlx-serve/logs/mlx-serve-<port>.log` | Persiste el log (`"off"` lo deshabilita). |
| `--version` | — | Imprime la versión y sale. |
| `--help` | — | Muestra esta ayuda. |

### Contexto, generación y muestreo
| Parámetro | Valor por defecto | Descripción |
|---|---|---|
| `--ctx-size <n>` | máx del modelo | Longitud máxima de contexto. |
| `--embedding-max-length <n>` | auto | Tope de tokens por entrada para `/v1/embeddings`; inputs sobre el límite → 400, sin truncado. |
| `--prompt <text>` | — | Ejecuta una sola petición y sale (sin servidor). |
| `--stream` | off | Streaming de tokens (con `--prompt`). |
| `--max-tokens <n>` | `100` | Máximo de tokens a generar; default en modo `--serve` cuando la petición lo omite. |
| `--temp <f>` | `0.0` (offline) / `1.0` (serve) | Temperatura. Default en serve si la petición omite `temperature`. |
| `--top-p <f>` | `1.0` | top_p default en serve. |
| `--top-k <n>` | `0` | top_k default en serve. |
| `--timeout <n>` | `300` | Timeout de bloqueo en segundos: aborta tras n s sin producir token (0 = ninguno). |
| `--reasoning-budget <n>` | ilimitado | Máximo de tokens de razonamiento por petición. |

### Memoria
| Parámetro | Valor por defecto | Descripción |
|---|---|---|
| `--os-reserve-gib <n>` | 1/8 de RAM (2–8 GB) | RAM fuera de todo plan de memoria para que macOS tenga hueco. `0` lo apaga. |
| `--skip-mem-preflight` | off | Omite la pre-verificación de RAM libre que rehaza una carga. Cuidado: un over-commit real puede crashear el servidor. |
| `--no-warmup-eager` | off | Omite el warmup eager al arranque y el primer warmup de un modelo. |
| `--warmup-full` | off | Compila los kernels Metal de un modelo ANTES de que reporte ready. Recomendado para benchmarking. |
| `--max-resident-models <n>` | `3` | Máximo de modelos cargados en memoria. |
| `--max-resident-mem <n>{{KB,MB,GB}}\|auto` | `auto` | Cap summed de bytes residentes entre todos los modelos. `0` lo deshabilita. |
| `--idle-evict-secs <n>` | off | Evita entradas `.ready` con refcount==0 tras n s de inactividad. |

### Prefill y KV cache
| Parámetro | Valor por defecto | Descripción |
|---|---|---|
| `--prefill-chunk <n>` | `8192` | Tokens máx por chunk de prefill. |
| `--prefill-decode-share <s>` | `0.25` | Fracción de tiempo de wall que mantienen los streams de decode mientras otra petición prefilla (0..0.9; 0 = antigua política). |
| `--prefix-cache-entries <n>` | `32` | Capacidad LRU del hot prefix cache en entradas (0 = sin reuso). |
| `--no-prefix-cache-ram` | off | Deshabilita el retención en RAM ociosa; un SSD tier aún persiste. |
| `--prefix-cache-mem <n>{{KB,MB,GB}}` | `2 GB` | Budget de KV-bytes del hot prefix cache. |
| `--prefix-cache-disk <n>{{KB,MB,GB}}` | off | SSD tier para el prefix cache; persiste bajo `~/.mlx-serve/kv-cache`. |
| `--shutdown-persist-secs <n>` | `45` | En SIGTERM, escribe hasta n s las slices del SSD tier pendientes antes de salir (0 = deshabilitar). |
| `--ssm-checkpoint-stride <n>` | `256` | Arquitecturas híbridas SSM: checkpoint de estado cada n tokens durante el prefill. |
| `--ssm-checkpoint-max <n>` | `16` | Cap de checkpoints SSM por entrada de cache. |
| `--wired-margin-gib <n>` | `8` | Hasta dónde puede llegar un plan bajo `iogpu.wired_limit_mb` (enteros 2..32). |
| `--kv-quant <mode>` | `off` | Cuantización del KV cache: `off`, `4`, `8`. |
| `--kv-attn-mode {{auto|dense|fused}}` | `auto` | Ruta de lectura del KV quantized (solo con `--kv-quant 4|8`). |
| `--tokenize-cache-entries <n>` | `4` | LRU por modelo del render de chat-template + tokenize. |

### Decodificación especulativa (drafters)
| Parámetro | Descripción |
|---|---|
| `--pld` / `--no-pld` | Prompt Lookup Decoding (ON por defecto; PLD = spec decode modelo-agnostic vía n-gramas). |
| `--pld-draft-len <n>` | `5` | Tokens de draft por paso PLD. |
| `--pld-key-len <n>` | `3` | Longitud de clave n-gram para PLD. |
| `--drafter <dir>` | Ruta a un checkpoint drafter (Gemma 4 cross-attention o DFlash block-drafter). |
| `--draft-block-size <n>` | auto | Tokens por ronda del drafter (E2B=2, E4B=4, 26B-A4B=4, 31B=8; DFlash usa su config). |
| `--no-drafter` | Nunca cargar un drafter, incluido el del checkpoint. |
| `--no-mtp` | Deshabilitar la cabeza MTP nativa de Qwen. |
| `--mtp` | Draft con cabeza MTP cargada (default en Metal/CUDA). |
| `--mtp-head-kv-quant` | Cuantiza el KV propio de la cabeza MTP qwen4. |
| `--mtp-min-depth <n>` | `1` | Mínimo de tokens que draftea una ronda MTP (1..8). |
| `--mtp-max-depth <n>` | adaptivo (hasta 8) | Máximo de tokens por ronda MTP. |
| `--mtp-typical <d>` | 0 | Typical MTP acceptance lossy opt-in. |
| `--mtp-tokenv3 <a>` | 0 | TokenV3 cascade lossy opt-in (0..1). |
| `--mtp-greedy-tail` | off | Las petición muestreadas draftean solo el primer token MTP por sampler, el resto por argmax. |
| `--max-mtp-ctx <n>` | `0` | MTP OFF pasado este número de tokens de contexto. |
| `--mtp-history-window <n>` | `0` | Ventana de prefill-history de MTP para prompts >16384 tokens. |
| `--dspark` | off | DeepSeek-V4 DSpark draft stages. |
| `--no-ds4-mtp` | off | ds4: no cargar la cabeza MTP draft automáticamente. |
| `--ple-gpu` | off | Qwen3.8-Flash-Next:gather de la tabla n-gram en la GPU. |

### Cuantización y precisión
| Parámetro | Descripción |
|---|---|
| `--int8-qk` | (NAX, dense Qwen) prefill attention con Q/K int8 desde ~32k tokens. |
| `--lm-head-mxfp8` / `--no-lm-head-mxfp8` | Cuantiza un lm_head bf16 denso a MXFP8 a carga. |
| `--decode-attn-quant` / `--no-decode-attn-quant` | Sirve decode desde copias quantizadas de las proyecciones de atención densas (INT8 g32 + NVFP4 en los últimos 20%). LOSSY. ON por defecto. |

### Engine selector (solo .gguf)
| Parámetro | Descripción |
|---|---|
| `--engine {{auto|ds4|llama}}` | `auto` (default) enruta al ds4 embebido los quants convertidos a ds4 (DeepSeek V4/V4.1, Qwen3.8 Flash Next, GLM 5.x) y a llama.cpp el resto. Los safetensors siempre corren en el motor MLX nativo y lo ignoran. |
| `--mlx-gguf` | EXPERIMENTAL: sirve .gguf en MLX en vez de llama.cpp. |
| `--ssd-streaming` | ds4/DeepSeek-V4-Flash solo: stream de pesos de expertos desde SSD. |

### Anotaciones / media (ANE)
| Parámetro | Descripción |
|---|---|
| `--no-vision` | Deshabilita el codificador de visión (ahora memoria). |
| `--ane-prefill` | Descarga una parte de las filas densas de MLP del prefill al ANE (qwen3_5-family, ≥96 GB RAM). |
| `--ane` | Sirve paquetes MLX densos qwen3_5 y Qwen3 en el ANE en vez de la GPU. |
| `--ane-slots <n>` | `1` | Peticiones por modelo del ANE a la vez (1..4). |
| `--ane-image` / `--ane-video` / `--ane-audio` | Descarga una parte de bloques DiT/ACE-Step al ANE. |
| `--w8a8` / `--no-w8a8` | Lineales de image/video/music/3D DiT como int8 x int8 rotados en los ANE. |
| `--ane-split <f>` | Fuerza la fracción de offload del media (0..1). |

### Distribuido (`--dist`)
| Parámetro | Descripción |
|---|---|
| `--dist <pipeline\|tensor>` | Sirve `--dist-model` entre este Mac y un worker por RDMA Thunderbolt (pipeline divide capas; tensor divide expertos MoE / filas de video). |
| `--dist-model <dir>` | Modelo que sirven los dos Macs (default `--model`). |
| `--dist-coordinator <ip:port>` | Dirección de este Mac que diala el worker. |
| `--dist-device <rdma_enX>` | Puerto RDMA hacia el worker. |
| `--dist-split <n>` | Pipeline: capas que se quedan aquí. |
| `--dist-size <n>` | `2` | Macs en el grupo (con este). |
| `--dist-join-timeout <s>` | `0`/`600` | Cuánto tiempo tras el arranque una worker faltante cuenta como grupo formándose. |

### Agents (tooling)
| Parámetro | Descripción |
|---|---|
| `--standaloneclaude` | Flag usado por el agent `claude`. |
| `--plugin-dir $HOME/.mlx-serve/` | Directorio de plugins del agent. |
| `--modelexport` | Exporta variables de modo al agent. |
| `CLAUDE_CODE_MAX_CONTEXT_TOKENS` / `CLAUDE_CODE_MAX_OUTPUT_TOKENS` | Variables que el agent `claude` lee. |

## Comparación con splash-m1

| Aspecto | splash-m1 | mlx-serve |
|---|---|---|
| Origen | wrapper Python → `launcher.py` → `serve-native` (C++/MLX) | binario Mach-O nativo |
| Descarga de modelos | HuggingFace (con `--model org/repo`) | `pull`/`run`, cache en `~/.mlx-serve` |
| Modelo por servidor | sí (`splash serve --model X`) | sí, bajo demanda (`--model-dir` + `/v1/load-model`) |
| Flag de engine | — | `--engine {auto,ds4,llama}` (solo gguf) |
| Spec decode | MTP/drafter básicos | PLD, MTP, DFlash, DSpark, drafter externo |
| Distribuido | — | `--dist` por RDMA Thunderbolt (pipeline/tensor) |
| ANE | limitado | prefill/decode/image/video/audio por ANE |
| Interfaz HTTP | Splash API | OpenAI/Anthropic/Ollama en `127.0.0.1:11234` |



on metrics 

this are json example but its incomplete data 
current enpoint http://127.0.0.1:8006/metrics.json 

{"counters":{"prompt_tokens_total":0,"prefill_tokens_total":0,"prefix_cache_tokens_total":0,"generation_tokens_total":0,"requests_success_total":0,"requests_cancelled_total":0,"requests_failed_total":0,"requests_rejected_total":0,"prefix_cache_queries_total":0,"prefix_cache_hits_total":0},"gauges":{"requests_running":1,"requests_waiting":0,"gpu_utilization_pct":90,"memory_mb":1720,"process_start_time_seconds":1796144169,"generation_tokens_live":239,"prefill_tokens_live":0,"prefill_tokens_expected":0,"requests_prefilling":0,"mlx_active_bytes":8,"mlx_cache_bytes":0,"ane_int8_bytes":0,"ane_layers":0,"ngram_warm_bytes":0,"weights_live_bytes":12041000128,"hot_cache_bytes":0,"live_kv_bytes":0,"hot_cache_parked_bytes":0,"hot_cache_checked_out_bytes":0,"hot_cache_evicted_billed_bytes":0,"hot_cache_evicted_live_bytes":0,"mlx_unattributed_bytes":0,"mlx_overbilled_bytes":12041000120,"batched_group_size":0},"decode_serial":{"spec_active":0,"head_release_pending":0,"grammar":0,"logprobs":0,"penalty":0,"embedded_engine":0,"arch":0,"pad_waste":0,"speech":0},"histograms":{"time_to_first_token_seconds":{"count":0,"sum":0,"bounds":[0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30.000000000000004,60.00000000000001,120.00000000000001,300,600],"bucket_counts":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]},"e2e_request_latency_seconds":{"count":0,"sum":0,"bounds":[0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30.000000000000004,60.00000000000001,120.00000000000001,300,600],"bucket_counts":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]},"prefill_time_seconds":{"count":0,"sum":0,"bounds":[0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30.000000000000004,60.00000000000001,120.00000000000001,300,600],"bucket_counts":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]},"decode_time_seconds":{"count":0,"sum":0,"bounds":[0.01,0.025,0.05,0.1,0.25,0.5,1,2.5,5,10,30.000000000000004,60.00000000000001,120.00000000000001,300,600],"bucket_counts":[0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0]},"prompt_tokens":{"count":0,"sum":0,"bounds":[32,128,256,512,1024,2048,4096,8192],"bucket_counts":[0,0,0,0,0,0,0,0,0]},"output_tokens":{"count":0,"sum":0,"bounds":[32,128,256,512,1024,2048,4096,8192],"bucket_counts":[0,0,0,0,0,0,0,0,0]}},"sessions":[],"usage":[]}



## Notas SplashManager (verificadas contra v26.11.4 en vivo)

- **v26.11.4 ignora `--llama-cache-entries` y `--llama-kv-quant` en las cargas
  GGUF por ruta** (`/v1/load-model`): la línea `[llama] context` siempre reporta
  `4 sequences × ctx, KV F16`. En memoria fitting, el KV efectivo de un GGUF
  es **4 secuencias × ctx × todas-las-capas full-size SWA** (el log imprime
  `using full-size SWA cache` — sin ahorro por sliding window).
- KV F16 por token para gpt-oss (24 capas × 8 kv_heads × head_dim 64 × 2 B):
  **2,048 B/token** → a ctx 131072 × 4 seq ≈ **25.8 GB de KV** + pesos
  (11.2 GB) ≈ 37 GB > el wired limit (~28 GB en un Mac de 32 GB) → OOM de
  Metal (`kIOGPUCommandBufferCallbackErrorOutOfMemory`) en el primer prefill.
  Ventanas seguras en 32 GB: ctx 16384–32768 (KV 1.6–3.2 GB).
- llama.cpp standalone con el mismo gguf a ctx 131072 estima **14.86 GiB**
  (SWA windowed + 1 secuencia) — la divergencia es de la integración de
  mlx-serve, no del modelo.
- El `load-model` responde el id real del modelo:
  `{"model":{"id":"unsloth/gpt-oss-20b-GGUF","state":"ready","bytes_resident":…}}`.
