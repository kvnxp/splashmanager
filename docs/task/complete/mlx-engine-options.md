# Task: mlx-serve engine options + Engine settings tabs

## Goal
Settings → Engine reorganizes into 3 tabs — **General** (default engine,
port, allow downloads), **Splash** (its card trio), **MLX-serve** (install
card + engine options). The mlx-serve memory/GPU/runtime knobs live in the
engine configuration — we launch one server per model, so engine-level
knobs apply per load; unset values omit the flag (engine default).

## Option set (mlx_options JSON map, keys → flags)
- Memory & GPU: `os_reserve_gib → --os-reserve-gib` (empty = 1/8 RAM, 0 = no
  reserve), `skip_mem_preflight → --skip-mem-preflight` (off default),
  `max_resident_mem → --max-resident-mem` (empty = auto, 0 = disabled),
  `wired_margin_gib → --wired-margin-gib` (empty = 8, 2..32).
- Runtime: `warmup` ("" eager · default, full → --warmup-full, skip →
  --no-warmup-eager), `prefill_chunk → --prefill-chunk`, `timeout →
  --timeout` (empty = 300, 0 = never), `log_level → --log-level`,
  `max_resident_models → --max-resident-models` (empty = 3),
  `prefix_cache_entries → --prefix-cache-entries` (empty = 32).
- `max_tokens` (server default when the client omits it — engine default is
  100) rides the existing mapping.

## Subtasks
- [x] 1. Store: `mlx_options` setting (JSON map) with getter/setter.
- [x] 2. Launch: the 10 mappings in `launchMLXServe` + argv tests
      (set → flags present; unset → omitted).
- [x] 3. API `MlxOptions`/`SetMlxOptions` + merge into the launch options
      at LoadModel; mygo bindings.
- [x] 4. Frontend: 3 tabs (General/Splash/MLX-serve); the MLX-serve tab
      hosts install + Memory & GPU + Runtime rows, auto-saved.
- [x] 5. Verify (build, tests, tsc) and move the task file to
      `docs/task/complete/`.
