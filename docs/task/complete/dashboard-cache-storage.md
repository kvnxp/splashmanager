# Task: Dashboard cache storage and clear

## Goal
Add cache disk usage to the Dashboard and a safe Clear Cache action. Show
cache file count, cache total size, and free disk space. Clearing is blocked
while a model engine is starting or loaded.

## Subtasks
- [x] 1. Backend: cache directories for Splash persistent cache
      (`cache_dir` setting or `~/splashmanager/cache`) and mlx-serve
      prefix cache (`~/.mlx-serve/kv-cache`).
- [x] 2. Backend API: `CacheStats` returns file count, total bytes, free bytes,
      and directory paths; `ClearCache` removes only app cache files and refuses
      when the managed process is starting or ready.
- [x] 3. Dashboard: Cache panel cards for files, cache size, free disk and
      Clear Cache button; refresh periodically while Dashboard is mounted.
- [x] 4. Confirmation: native modal explains cache impact and requires explicit
      confirmation; surface success/error via Toast/modal.
- [x] 5. Tests: count/sum, free disk, clear blocked while loaded, clear success,
      custom cache dir and mlx kv-cache.
- [x] 6. Verify Go tests, typecheck/build, then move task to complete.
