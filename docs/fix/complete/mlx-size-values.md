# Fix: mlx-serve size values rejected (`4G` vs `4GB`)

## Goal
mlx-serve launches fail at argument parsing with
`--prefix-cache-disk: expected '<n>{MB,GB,KB}' or '0'/'off'; got '4G'`
(verified against the bundled mlx-serve 26.11.4 binary: single-letter
units `G`/`M`/`K`, fractions like `1.5GB`, spaces like `4 GB`, `GiB` and
`TB` are all rejected with exit 1, while `4GB`, `4gb`, `4096MB` and bare
integers start normally). The `[mem] MLX buffer-pool cap 2048 MB (was
31129 MB)` line on the same log is unrelated noise: the binary prints it
on every invocation, including `--help` and parse failures.

Root cause: the shared UI size helper (`sizeInput`/`formatSizeValue` in
`app/src/format.ts`) stores Splash-engine dialect (`24G`, `4096M`,
`1.5G`, bare bytes). Splash accepts that dialect for its size flags
(`28G`, `28GB`, `2.5G` — docs/server.md), but `launchMLXServe` passed
the stored string verbatim to mlx-serve flags whose grammar is stricter
(`<n>{KB,MB,GB}`). The app default `prefixDisk = "4G"` therefore crashed
every mlx-serve launch unless the user had set `prefix_cache_disk=off/0`.

Audit of size-typed values across engines:
- Splash (`buildServeArgs`): `max_memory`, `max_cache_disk`,
  `max_cache_disk_writes` store exact bytes; per-model `expert_memory`,
  `ple_memory`, `sparse_kv_memory` store `16G`-style strings. Both forms
  are valid Splash grammar — unaffected.
- mlx-serve (`launchMLXServe`): `max_resident_mem` and
  `prefix_cache_disk` are size flags fed by the same UI helper — broken
  for any suffixed value. `prefix_cache_mem` (same grammar, engine
  default `2GB`) was not mapped at all.
- llama.cpp (`launchLlamaCpp`): `llama_cache_ram` stores a plain MiB
  count — unaffected.
- Plain-number lookalikes are fine in both dialects: `os_reserve_gib`,
  `wired_margin_gib` (GiB integers), `idle_release` (exact seconds),
  `max_context` (exact tokens).

## Subtasks
- [x] 1. Go launcher translation (`app/splash/engine_launch.go`)
      Add `normalizeMLXSize`: parse the stored/UI dialect (bare bytes,
      `B/K/M/G/T`, `KB/MB/GB/TB`, `KiB/MiB/GiB/TiB`, fractions, spaces,
      any case) and emit mlx-serve grammar (integer + `KB|MB|GB`,
      largest exact unit, otherwise MB/KB with sub-KB rounded up);
      pass sentinels `0`/`off`/`auto` through lowercase; leave
      unparseable values untouched so the engine error names them.
      Apply it to `--max-resident-mem`, `--prefix-cache-disk` (app
      default becomes `4GB`), and wire `--prefix-cache-mem` through
      the same helper.
- [x] 2. Tests (`app/splash/engine_launch_test.go`)
      Update the `4G`/`8G` expectations to `4GB`/`8GB`; add a table
      test covering stored-dialect inputs (`24G`, `2500M`, `1.5G`,
      `2T`, bare bytes, `4 GB`, `4GiB`), sentinels (`off`/`OFF`/`0`
      omit the disk flag, `auto`/`0` ride for resident mem), the
      `prefix_cache_mem` mapping, and garbage passthrough.
- [x] 3. UI/docs wording
      Note the launch-time dialect translation where the stored form
      is described (`app/src/format.ts`, `app/src/views/settings.ts`
      comment) and fix `docs/architecture.md` (`--prefix-cache-disk
      4G` → `4GB`).
- [x] 4. Verification
      `go test ./...` and `go vet ./...` in `app/`; confirm with the
      bundled binary that the generated forms (`4GB`, `1536MB`,
      `2048GB`, `16GB`) are accepted; move this fix to
      `docs/fix/complete/`.
- [x] 5. Unit select labels
      Show the full unit text in the size selects (`KB`, `MB`, `GB`,
      `TB` instead of `K`, `M`, `G`, `T`) so users can tell what each
      unit means; stored values stay single-letter. Align the related
      hint/tooltip examples (`24 G` → `24 GB`, etc.) and verify with
      `bun run typecheck`.
- [x] 6. Version bump to 0.1.1 (dev only)
      Bump the local-dev version placeholder `0.1.0` → `0.1.1` in
      `app/mygo.config.ts` and the matching mention in `README.md`
      (patch bump for this fix). No release cut at that point: no
      merge to `main`, no `v0.1.1` tag.
- [x] 7. Cut release 0.1.1 (per `docs/release.md`)
      Merge `dev` → `main`, add `docs/release-notes/0.1.1.md` on
      `main`, tag `v0.1.1` and push the tag; verify the Release
      workflow publishes the DMG + `SHA256SUMS` with those notes.
      Then check this item and move this fix to `docs/fix/complete/`.
