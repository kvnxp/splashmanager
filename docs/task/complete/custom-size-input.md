# Task: Custom size input with unit selector

## Goal
When a user picks Custom… on a byte-size field, asking for raw bytes
(e.g. 17179869184) makes the user compute 16 × 2^30 by hand. Replace the
custom input with a value + unit pair (e.g. 27 + G → 27G / 28991029248) so
sizing fields are entered in human units. The engine already accepts
suffixed sizes binary-style (28G = 28 GiB; docs/server.md), so the stored
value can stay the exact byte count for Settings fields and the suffixed
form for model fields — only the entry UX changes.

In scope (byte-size fields):
- Settings → General: max_memory, max_cache_disk, max_cache_disk_writes
  (kind "choice", stored as exact bytes).
- Model modal: expert_memory, ple_memory, sparse_kv_memory
  (choiceField Custom, stored as entered; "off" preset stays).

Out of scope: decode_share (0–1), max_image_patches (pixels), max_context
(tokens), cache_dir and other text fields — their Custom stays free text.

## Subtasks
- [x] 1. Shared size-input component (src/format.ts helpers + a builder in
      src/views/models.ts or a shared module): parseSizeValue(value) →
      {amount, unit}; formatSizeValue(amount, unit) → stored string.
      Units: B/K/M/G/T (binary multipliers 1/2^10/2^20/2^30/2^40).
      Legacy raw-byte values (>= 1024 without suffix) split to the largest
      exact unit on load; suffixed values (27G, 1200M) parse into their unit.
      Files: app/src/format.ts, app/src/views/models.ts,
      app/src/views/settings.ts.
- [x] 2. Model modal: expert/ple/sparse_kv Custom becomes value+unit
      controls feeding the same read() contract; off preset untouched.
      Files: app/src/views/models.ts.
- [x] 3. Settings rowControl: kind "choice" gains an opt-in size mode for
      the three byte fields; read() returns exact bytes (default unit B
      preserves today's raw-byte entry). Update descriptions: "presets and
      Custom are exact bytes" → Custom takes a value + unit.
      Files: app/src/views/settings.ts.
- [x] 4. Verify: `bun run typecheck`, `bun run build:web`; check off each
      subtask; move this file to docs/task/complete/.
      Result: typecheck + web build pass; parse/format round-trips verified
      (27 G → 28991029248 bytes; 17179869184 → 16 G; 1200M → 1200 M).
