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
// SplashManager terms instead.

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
// fractional_q4-only Glimmer support. It returns a fatal message (do not
// launch — the engine would reject the pair in prepare) or a non-fatal
// warning (the load proceeds but degraded), never both. Non-Glimmer and
// unquantized targets, and unreadable configs, pass silently: the engine
// stays the judge of anything we cannot read.
func glimmerPreflight(modelPath, draftPath string) (fatal, warn string) {
	modelType, targetMode := modelQuantization(modelPath)
	if modelType != "muse_glimmer" || targetMode == "" {
		return "", ""
	}
	if draftPath != "" {
		if _, draftMode := modelQuantization(draftPath); draftMode != "" && draftMode != fractionalQ4Mode {
			return fmt.Sprintf("Splash engine cannot load this Glimmer pair: target quantization %q with a %q draft. The Splash engine only loads Muse Glimmer fractional_q4 checkpoints (Meta's packed format) — with quantized weights only a fractional_q4 draft works. This MLX affine repack pair is made for oMLX: remove the draft to serve it text-only (the vision tower will be skipped), use Meta's fractional_q4 Glimmer and draft, or run the pair in oMLX.",
				targetMode, draftMode), ""
		}
	}
	if targetMode != fractionalQ4Mode {
		return "", fmt.Sprintf("Glimmer target uses %q quantization, not fractional_q4: the Splash engine will serve it text-only (its vision tower layout does not match the fractional_q4 expectation).",
			targetMode)
	}
	return "", ""
}
