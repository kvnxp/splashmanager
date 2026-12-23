package splash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"splashmanager/store"
)

func writeModelConfig(t *testing.T, dir, config string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if config != "" {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const (
	glimmerAffine     = `{"model_type":"muse_glimmer","quantization":{"mode":"affine","bits":4,"group_size":64}}`
	glimmerFractional = `{"model_type":"muse_glimmer","quantization":{"mode":"fractional_q4","bits":4,"group_size":256}}`
	glimmerBF16       = `{"model_type":"muse_glimmer","dtype":"bfloat16"}`
	otherAffine       = `{"model_type":"qwen3","quantization":{"mode":"affine","bits":4}}`
	draftAffine       = `{"model_type":"qwen3","architectures":["DFlash2DraftModel"],"quantization":{"mode":"affine","bits":4,"group_size":64}}`
	draftFractional   = `{"model_type":"qwen3","architectures":["DFlash2DraftModel"],"quantization":{"mode":"fractional_q4","bits":4}}`
)

func TestGlimmerPreflight(t *testing.T) {
	// wantWarnText is a substring the warning must carry; "" means no
	// warning. The preflight never rejects: every case still launches.
	cases := []struct {
		name         string
		target       string
		draft        string // "" = no draft attached
		wantWarnText string
	}{
		{name: "non-glimmer affine passes", target: otherAffine, draft: draftAffine},
		{name: "glimmer bf16 passes", target: glimmerBF16, draft: draftAffine},
		{name: "fractional pair passes", target: glimmerFractional, draft: draftFractional},
		{name: "affine pair warns", target: glimmerAffine, draft: draftAffine, wantWarnText: "fractional_q4"},
		{name: "fractional target + affine draft warns", target: glimmerFractional, draft: draftAffine, wantWarnText: "fractional_q4"},
		{name: "affine target without draft warns", target: glimmerAffine, wantWarnText: "text-only"},
		{name: "affine target + fractional draft warns", target: glimmerAffine, draft: draftFractional, wantWarnText: "text-only"},
		{name: "fractional target without draft passes", target: glimmerFractional},
		{name: "missing configs pass", target: "", draft: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			target := writeModelConfig(t, filepath.Join(root, "target"), tc.target)
			draft := ""
			if tc.draft != "" {
				draft = writeModelConfig(t, filepath.Join(root, "draft"), tc.draft)
			}
			warn := glimmerPreflight(target, draft)
			if tc.wantWarnText == "" {
				if warn != "" {
					t.Fatalf("warn = %q, want none", warn)
				}
			} else if !strings.Contains(warn, tc.wantWarnText) {
				t.Fatalf("warn = %q, want it to mention %q", warn, tc.wantWarnText)
			}
		})
	}
}

// fakeSplashRuntime is a temp runtime root whose `splash` wrapper makes
// launchCmd resolve without a real engine install.
func fakeSplashRuntime(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "runtime")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "splash"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "install"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "install", "launcher.py"), []byte("# fake launcher\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLaunchEngineSplashGlimmerPreflight(t *testing.T) {
	root := t.TempDir()
	target := writeModelConfig(t, filepath.Join(root, "target"), glimmerAffine)
	draft := writeModelConfig(t, filepath.Join(root, "draft"), draftAffine)
	bin := fakeSplashRuntime(t)

	// the affine pair still launches: warning only, and the plan keeps
	// the draft so the engine gets its own attempt
	ovr := map[string]any{store.OverrideDraftPath: draft}
	plan, err := launchEngine(EngineSplash, bin, "m", target, "mlx", ovr, nil, 8000, false)
	if err != nil {
		t.Fatalf("affine pair must not be blocked: %v", err)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "fractional_q4") {
		t.Fatalf("warnings = %v, want one fractional_q4 warning", plan.Warnings)
	}
	if joined := strings.Join(plan.Args, " "); !strings.Contains(joined, "--draft-model") || !strings.Contains(joined, draft) {
		t.Fatalf("plan lost the draft flag: %q", joined)
	}

	// without the draft the load proceeds with the text-only warning attached
	plan, err = launchEngine(EngineSplash, bin, "m", target, "mlx", nil, nil, 8000, false)
	if err != nil {
		t.Fatalf("affine target without draft: %v", err)
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "text-only") {
		t.Fatalf("warnings = %v, want one text-only warning", plan.Warnings)
	}
}
