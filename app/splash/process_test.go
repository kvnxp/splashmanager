package splash

import (
	"path/filepath"
	"slices"
	"testing"

	"splashmanager/store"
)

func TestBuildServeArgs(t *testing.T) {
	args := buildServeArgs("/models/x", map[string]any{
		store.OverrideMaxContext: "32768",
		store.OverrideExpertMem:  "4294967296",
	}, map[string]string{
		"max_memory":     "auto",
		"max_cache_disk": "17179869184",
		"idle_sleep":     "prevent",
		"persistent_cache": "on",
		"prefill_bound_ms": "2000",
		"activations":       "bf16", // not accepted by the real binary — must be dropped
		"empty_option":      "",
	})
	want := []string{
		"serve-native", "/models/x", "32768", "auto", "17179869184",
		"--idle-sleep", "prevent",
		"--prefill-bound-ms", "2000",
		"--expert-memory", "4294967296",
		"--persistent-cache", "on",
		"--cache-dir", filepath.Join(store.DataDir(), "cache"),
	}
	if !slices.Equal(args, want) {
		t.Errorf("args mismatch\n got: %q\nwant: %q", args, want)
	}
}

func TestBuildServeArgsDefaults(t *testing.T) {
	args := buildServeArgs("/models/y", nil, nil)
	want := []string{"serve-native", "/models/y", "auto", "auto",
		"--persistent-cache", "on", "--cache-dir", filepath.Join(store.DataDir(), "cache")}
	if !slices.Equal(args, want) {
		t.Errorf("args mismatch\n got: %q\nwant: %q", args, want)
	}
}
