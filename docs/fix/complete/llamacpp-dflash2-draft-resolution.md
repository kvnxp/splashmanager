# Fix: resolve llama.cpp DFlash2 drafts correctly

## Goal
Ensure an external DFlash2 GGUF draft produces exactly one compatible speculative-decoding type and cannot be confused with an MLX draft or Qwen4 MTP defaults.

## Subtasks
- [x] 1. Resolve llama.cpp drafts to a concrete GGUF file before launch
      For llama.cpp, a draft directory must contain a valid `.gguf`; otherwise launch fails with a clear model-property error instead of passing the directory.
      If several GGUF files exist, prefer a filename containing `dflash2`, then a non-shard draft file.

- [x] 2. Infer speculative type from the draft
      Detect `dflash2` in the draft path/name and force `draft-dflash2`.
      Detect ordinary `dflash` and use `draft-dflash`; otherwise preserve an explicit user selection.
      Emit exactly one `--spec-type`.

- [x] 3. Prevent conflicting Qwen4 defaults
      Apply `mtp-ngram` only when there is no external draft path.
      With an external DFlash2 draft, omit `draft-simple`, MTP, and Ngram modifiers unless the user explicitly selected a combined mode.
      Do not automatically add Ngram options to a DFlash2 launch.

- [x] 4. Add draft-specific recommended defaults
      When the selected draft is DFlash2 and the user has not set a draft-token override, default `--spec-draft-n-max` to `7`.
      Update the UI hint to explain the DFlash2 block recommendation.

- [x] 5. Filter incompatible drafts in the model picker
      When the effective engine is llama.cpp, show only registered draft candidates whose path resolves to a GGUF file.
      Keep MLX drafts available for Splash/MLX-serve.

- [x] 6. Add regression coverage and verify
      Test MLX-directory rejection, DFlash2 GGUF selection, one `--spec-type`, no MTP/Ngram leakage, and the DFlash2 token default of 7.
      Run Go tests and the web build.
