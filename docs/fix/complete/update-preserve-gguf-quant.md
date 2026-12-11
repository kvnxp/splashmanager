# Fix: model updates preserve the installed quantization

## Goal
When Update is pressed, download only the provider files that correspond to
the model's currently installed quantization and format. Never download every
GGUF quant or every unrelated safetensors variant.

## Subtasks
- [x] 1. `updateModel` derives the quant family from `m.quant` and local files,
      including shard suffixes.
- [x] 2. GGUF updates download only matching quant/shard files (for example
      UD-IQ4_XS, Q4_K_M); auxiliary tokenizer/config files stay included.
- [x] 3. MLX updates preserve the local safetensors family and exclude other
      quant packs.
- [x] 4. Update opens the existing repo download modal, preselecting the
      installed quantization and requiring an explicit Update confirmation.
- [x] 5. Update never replaces Load: model rows show Load and, when an update is
      available, a separate Update action.
