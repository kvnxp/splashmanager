package splash

// EngineKind identifies the inference engine a load runs. Adding a future
// engine means adding one constant here, one entry in EngineKinds and one
// launch branch — the manager and the UI key off it.
type EngineKind string

const (
	// EngineSplash runs the Splash runtime: launcher → native engine
	// (SPLH pipe) → Python HTTP server.
	EngineSplash EngineKind = "splash"
	// EngineMLXServe runs the standalone mlx-serve native server: its own
	// Mach-O binary serves the OpenAI/Anthropic/Ollama HTTP surface itself.
	EngineMLXServe EngineKind = "mlx-serve"
)

// EngineKinds lists every engine the app can run, in display order.
func EngineKinds() []EngineKind {
	return []EngineKind{EngineSplash, EngineMLXServe}
}

// Label returns the human name of the kind.
func (k EngineKind) Label() string {
	if k == EngineMLXServe {
		return "MLX-serve"
	}
	return "Splash"
}

// Valid reports whether the kind is known.
func (k EngineKind) Valid() bool {
	return k == EngineSplash || k == EngineMLXServe
}

// EngineKindFrom parses a kind string; unknown values fall back to the
// default engine (splash).
func EngineKindFrom(s string) EngineKind {
	if k, ok := map[string]EngineKind{
		"splash":    EngineSplash,
		"mlx-serve": EngineMLXServe,
	}[s]; ok {
		return k
	}
	return EngineSplash
}
