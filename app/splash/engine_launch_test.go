package splash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEngineKinds(t *testing.T) {
	if got := EngineKinds(); len(got) != 2 || got[0] != EngineSplash || got[1] != EngineMLXServe {
		t.Fatalf("kinds: %+v", got)
	}
	if EngineSplash.Label() != "Splash" || EngineMLXServe.Label() != "MLX-serve" {
		t.Fatalf("labels: %q %q", EngineSplash.Label(), EngineMLXServe.Label())
	}
	if !EngineSplash.Valid() || !EngineMLXServe.Valid() || EngineKindFrom("nope") != EngineSplash {
		t.Fatalf("validity: %v %v %v", EngineSplash.Valid(), EngineMLXServe.Valid(), EngineKindFrom("nope"))
	}
}

func TestLaunchEngineMLXServe(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := launchEngine(EngineMLXServe, bin, "qwen3.6", "/models/qwen3.6", map[string]any{
		"max_context": "32768",
	}, map[string]string{"max_tokens": "512"}, 8123, false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Kind != EngineMLXServe || plan.Bin != bin {
		t.Fatalf("plan: %+v", plan)
	}
	joined := strings.Join(plan.Args, " ")
	for _, want := range []string{
		"serve --host 127.0.0.1 --port 8123 --metrics --max-tokens 512 --ctx-size 32768",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}
	// the model dir is NOT passed: mlx-serve discovers models as siblings of
	// a --model-dir parent, so a model dir discovers nothing — the model
	// loads by path via /v1/load-model after the server listens
	if strings.Contains(joined, "--model-dir") {
		t.Errorf("headless launch must not pass --model-dir: %q", joined)
	}
	if !strings.Contains(plan.Env[0], "DYLD_LIBRARY_PATH="+filepath.Join(filepath.Dir(bin), "lib")) {
		t.Fatalf("env: %v", plan.Env)
	}
}

func TestLaunchEngineSplashKeepsLauncher(t *testing.T) {
	// the Splash kind still resolves through the runtime launcher
	plan, err := launchEngine(EngineSplash, filepath.Join(t.TempDir(), "missing"), "m", "/models/x", nil, nil, 8000, false)
	if err == nil {
		t.Fatalf("expected the missing runtime to fail the splash launch: %+v", plan)
	}
}

func TestLaunchMLXServeModelType(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mlx-serve")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// a pure LLM runs without the vision encoder
	plan := launchMLXServe(bin, "/models/x", map[string]any{"model_type": "llm"}, nil, 8000)
	if got := strings.Join(plan.Args, " "); !strings.Contains(got, "--no-vision") {
		t.Fatalf("llm tag should add --no-vision: %q", got)
	}
	// a VLM keeps vision on (no flag)
	plan = launchMLXServe(bin, "/models/x", map[string]any{"model_type": "vlm"}, nil, 8000)
	if got := strings.Join(plan.Args, " "); strings.Contains(got, "--no-vision") {
		t.Fatalf("vlm tag must not add --no-vision: %q", got)
	}
	// no tag → default behavior, no flag
	plan = launchMLXServe(bin, "/models/x", map[string]any{}, nil, 8000)
	if got := strings.Join(plan.Args, " "); strings.Contains(got, "--no-vision") {
		t.Fatalf("empty tag must not add --no-vision: %q", got)
	}
}
