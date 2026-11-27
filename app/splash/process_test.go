package splash

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"splashmanager/store"
)

func TestBuildServeArgs(t *testing.T) {
	args := buildServeArgs("gemma-test", "/models/x", map[string]any{
		store.OverrideMaxContext: "32768",
		store.OverrideExpertMem:  "4294967296",
		store.OverrideDraftPath:  "/drafts/gemma-dflash2",
	}, map[string]string{
		"max_memory":       "auto",
		"max_cache_disk":   "17179869184",
		"idle_sleep":       "allow",
		"persistent_cache": "on",
		"prefill_bound_ms": "2000",
		"activations":      "bf16", // serve accepts it on 1.7.3
		"relaunch_context": "1024", // serve-native-only — must be dropped
		"unknown_option":   "x",
	}, 8000)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"serve --model local/gemma-test --model-dir /models/x --port 8000 --offline",
		"--allow-idle-sleep",
		"--draft-model /drafts/gemma-dflash2",
		"--max-context 32768",
		"--max-memory auto",
		"--max-cache-disk 17179869184",
		"--activations bf16",
		"--prefill-bound-ms 2000",
		"--persistent-cache on",
		"--cache-dir " + filepath.Join(store.DataDir(), "cache"),
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, banned := range []string{"--relaunch-context", "--unknown-option", "--max-image-patches"} {
		if strings.Contains(joined, banned) {
			t.Errorf("unexpected %q in %s", banned, joined)
		}
	}
}

func TestBuildServeArgsDefaults(t *testing.T) {
	args := buildServeArgs("m", "/models/y", nil, nil, 8123)
	want := []string{"serve", "--model", "local/m", "--model-dir", "/models/y", "--port", "8123", "--offline"}
	if !slices.Equal(args, want) {
		t.Errorf("args mismatch\n got: %q\nwant: %q", args, want)
	}
}

func TestBuildServeArgsCacheOff(t *testing.T) {
	args := buildServeArgs("m", "/models/y", nil, map[string]string{"persistent_cache": "off"}, 8000)
	if strings.Contains(strings.Join(args, " "), "--cache-dir") {
		t.Errorf("cache dir passed with persistent cache off: %q", args)
	}
}

func TestLauncherFor(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "splash"), []byte("#!/bin/sh\nexec engine/splash \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "engine"), 0o755); err != nil {
		t.Fatal(err)
	}
	// the engine is a Mach-O: 64-bit little-endian magic
	if err := os.WriteFile(filepath.Join(root, "engine", "splash"), append([]byte{0xcf, 0xfa, 0xed, 0xfe}, make([]byte, 16)...), 0o755); err != nil {
		t.Fatal(err)
	}
	// engine inside <root>/engine → root's script launcher
	got, err := launcherFor(filepath.Join(root, "engine", "splash"))
	if err != nil || got != filepath.Join(root, "splash") {
		t.Fatalf("got %q %v", got, err)
	}
	// direct launcher (a script) used as-is
	if got, err = launcherFor(filepath.Join(root, "splash")); err != nil || got != filepath.Join(root, "splash") {
		t.Fatalf("got %q %v", got, err)
	}
	// missing path → error
	if _, err := launcherFor(filepath.Join(root, "missing")); err == nil {
		t.Fatal("expected error for missing path")
	}
}

func TestTailBuf(t *testing.T) {
	tb := newTailBuf(100)
	_, _ = tb.Write([]byte("first line\nsecond line\n"))
	got := tb.String()
	if got != "first line\nsecond line\n" {
		t.Fatalf("short write kept: %q", got)
	}
	_, _ = tb.Write([]byte("0123456789abcdefx\n")) // overflows: trims to whole lines
	if got = tb.String(); len(got) > 16 || got[len(got)-1] != '\n' {
		t.Fatalf("tail not trimmed to whole lines: %q", got)
	}
}
