# Task: Custom llama.cpp runners

## Goal
Allow users to register, label, manage, and select unofficial or custom llama.cpp builds per model, while preserving the existing managed and official llama.cpp installation behavior.

## Subtasks
- [x] 1. Define the custom runner data model
      Add an explicit custom-runner identity separate from the llama.cpp version string:
      `id`, `tag`, `display_name`, `source_path`, `installed_path`, `version`, `architecture`, `size`, `created_at`, and `current` state.
      Official managed versions and custom runners must not overwrite or share each other's directories.

- [x] 2. Add custom runner storage and backend APIs
      Store custom runner metadata in SQLite or in a dedicated JSON registry under the app data directory.
      Add APIs to browse an archive or executable, validate and import it, list custom runners, set the active runner, and remove a runner.
      Imports must support `.tar.gz`, `.zip`, and a standalone executable, and must reject invalid or missing `llama-server` binaries.

- [x] 3. Install and normalize imported runners
      Copy custom runners into a dedicated managed location such as `~/splashmanager/engines/llama-cpp/custom/<stable-id>/`.
      Locate `llama-server` after unpacking archives, including nested and stripped archive layouts.
      Preserve the executable permissions and required sibling libraries, then quarantine-strip macOS downloads.
      Derive a version hint from the archive filename or binary output when possible; the user tag remains the human-readable name.

- [x] 4. Add the llama.cpp custom-runners UI
      In `Settings -> Engine -> llama.cpp`, add a `CUSTOM RUNNERS` section with `+ Add`.
      The add flow should browse a file, let the user enter a required tag, show import progress and validation status, and finish with a custom runner row.
      Each runner row should show tag, detected version or fallback label, source filename, size, and actions to set active, set as default, or remove.
      Keep official `INSTALLED VERSIONS` separate from custom runners.

- [x] 5. Add per-model runner selection
      Extend model properties so that GGUF models can select:
      `Auto/Default llama.cpp`, an official llama.cpp version, and one of the registered custom runner tags.
      Store the selection as a separate per-model override instead of replacing the existing engine-kind override.
      In the launch pipeline, resolve the selected runner to an executable path only when the effective engine is llama.cpp.

- [x] 6. Resolve runner precedence and fallback
      Define precedence as:
      1. Per-model custom runner or official runner override
      2. General llama.cpp runner default
      3. Existing app-managed llama.cpp `current` version
      Ensure pinned runner choices do not silently fall back to another llama.cpp runner or engine build.
      Preserve existing fallback behavior for engine kinds such as MLX-serve and Splash.

- [x] 7. Surface runner state and errors
      Show the active runner in model properties, the llama.cpp settings card, and the Dashboard/System area.
      Add Logs output for archive validation, extraction, executable selection, missing libraries, launch errors, and removal.
      Display clear UI errors for unsupported files, duplicate tags, missing `llama-server`, and invalid executable architecture.

- [x] 8. Test and verify custom runners
      Add Go tests for archive validation/extraction, runner metadata, tag uniqueness, active-runner resolution, remove behavior, and per-model launch-path precedence.
      Add frontend build/typecheck verification and a focused UI test or controlled manual runner installation test.
      If implementation changes launch behavior, rerun existing engine fallback and llama.cpp launch tests.
