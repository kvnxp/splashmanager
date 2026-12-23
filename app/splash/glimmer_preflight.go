package splash

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// The Splash engine only loads Muse Glimmer checkpoints in Meta's packed
// fractional_q4 format: with quantized target weights only a fractional_q4
// draft works, and its vision-tower loader expects the fractional_q4
// layout. MLX affine repacks of Glimmer (e.g. seudonym's QAD/QAT pair,
// made for oMLX) therefore fail its prepare step with cryptic errors
// ("only Muse Glimmer's fractional_q4 draft loads quantized weights",
// "vision tensor shape mismatch"). glimmerPreflight detects the pair from
// the config.json quantization modes before launch and explains it in
// SplashManager terms — as a warning only: it never blocks the engine's
// own load attempt, whose prepare result stays the authority.

// fractionalQ4Mode is the quantization mode of Meta's packed Glimmer
// checkpoints (group_size 256).
const fractionalQ4Mode = "fractional_q4"

// modelQuantization reads a model dir's config.json: its model_type and
// quantization mode (from "quantization" or "quantization_config").
// Missing/unreadable config yields empty strings.
func modelQuantization(dir string) (modelType, mode string) {
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return "", ""
	}
	var cfg struct {
		ModelType    string `json:"model_type"`
		Quantization *struct {
			Mode string `json:"mode"`
		} `json:"quantization"`
		QuantizationConfig *struct {
			Mode string `json:"mode"`
		} `json:"quantization_config"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return "", ""
	}
	mode = ""
	if cfg.Quantization != nil {
		mode = cfg.Quantization.Mode
	}
	if mode == "" && cfg.QuantizationConfig != nil {
		mode = cfg.QuantizationConfig.Mode
	}
	return cfg.ModelType, mode
}

// glimmerPreflight checks a Muse Glimmer load against the Splash engine's
// fractional_q4-only Glimmer support and returns a warning to log before
// launch ("" when nothing looks off). It NEVER rejects the launch:
// SplashManager must not block the engine from trying — the engine's own
// prepare result decides. Non-Glimmer and unquantized targets, and
// unreadable configs, pass silently.
func glimmerPreflight(modelPath, draftPath string) string {
	modelType, targetMode := modelQuantization(modelPath)
	if modelType != "muse_glimmer" || targetMode == "" {
		return ""
	}
	if draftPath != "" {
		if _, draftMode := modelQuantization(draftPath); draftMode != "" && draftMode != fractionalQ4Mode {
			return fmt.Sprintf("Glimmer pair may be rejected by the Splash engine in prepare: target quantization %q with a %q draft (only a fractional_q4 draft loads quantized Glimmer weights). Attempting the load anyway; if prepare fails, remove the draft to serve text-only, use Meta's fractional_q4 Glimmer and draft, or run the pair in oMLX.",
				targetMode, draftMode)
		}
	}
	if targetMode != fractionalQ4Mode {
		return fmt.Sprintf("Glimmer target uses %q quantization, not fractional_q4: the Splash engine will serve it text-only (its vision tower layout does not match the fractional_q4 expectation).",
			targetMode)
	}
	return ""
}
