package splash

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"splashmanager/store"
)

func TestCacheStatsAndClear(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cacheDir := filepath.Join(dir, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "a.cache"), make([]byte, 1234), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, "b.cache"), make([]byte, 2345), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.SetLaunchOptions(map[string]string{"persistent_cache": "on", "cache_dir": cacheDir}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	stats := s.API().CacheStats()
	if stats.Files != 2 || stats.Bytes != 3579 {
		t.Fatalf("cache stats: %+v", stats)
	}
	pm := s.pm
	pm.status = "ready"
	// clearing works while a model is loaded
	if err := s.API().ClearCache(); err != nil {
		t.Fatal(err)
	}
	stats = s.API().CacheStats()
	if stats.Files != 0 || stats.Bytes != 0 {
		t.Fatalf("cache not cleared: %+v", stats)
	}
}

func TestDraftMemoryBytes(t *testing.T) {
	dir := t.TempDir()
	gguf := filepath.Join(dir, "MiniCPM5-DSpark.gguf")
	if err := os.WriteFile(gguf, make([]byte, 1234), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := draftMemoryBytes(EngineLlamaCpp, gguf); got != 1234 {
		t.Fatalf("llama.cpp DSpark draft bytes = %d, want 1234", got)
	}
	if got := draftMemoryBytes(EngineMLXServe, gguf); got != 0 {
		t.Fatalf("mlx-serve must not count DSpark draft: got %d", got)
	}
	if got := draftMemoryBytes(EngineSplash, gguf); got != 0 {
		t.Fatalf("Splash must not count DSpark draft: got %d", got)
	}

	dflashDir := filepath.Join(dir, "Inkling-DFlash2")
	if err := os.MkdirAll(dflashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dflashDir, "draft.safetensors"), make([]byte, 2345), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := draftMemoryBytes(EngineSplash, dflashDir); got != 2345 {
		t.Fatalf("Splash DFlash2 draft bytes = %d, want 2345", got)
	}
	if got := draftMemoryBytes(EngineMLXServe, dflashDir); got != 2345 {
		t.Fatalf("mlx-serve DFlash2 draft bytes = %d, want 2345", got)
	}

	if got := draftMemoryBytes(EngineLlamaCpp, filepath.Join(dir, "missing.gguf")); got != 0 {
		t.Fatalf("missing llama.cpp draft must add zero: got %d", got)
	}
}

func TestDeleteModelGuardsAndDeletes(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}

	defer st.Close()
	svc := NewService("http://127.0.0.1:1")
	svc.SetStore(st)
	api := svc.API()

	modelDir := filepath.Join(dir, "mymodel")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "config.json"), []byte(`{"model_type":"test","quantization":{"bits":4}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.AddFolder(dir); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "mymodel", Path: modelDir, Format: "mlx", Family: "test", Quant: "4-bit", Size: 10}); err != nil {
		t.Fatal(err)
	}

	// a model the managed engine is serving: refused
	pm := svc.pm
	pm.mu.Lock()
	pm.status, pm.loadID = "ready", "mymodel"
	pm.mu.Unlock()
	if err := api.DeleteModel("mymodel"); err == nil {
		t.Fatal("delete refused for a serving model")
	}

	// idle: the directory is removed and the registry row + override go
	pm.mu.Lock()
	pm.status, pm.loadID = "stopped", ""
	pm.mu.Unlock()
	if err := api.DeleteModel("mymodel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(modelDir); !os.IsNotExist(err) {
		t.Fatalf("model directory not removed: %v", err)
	}
	ms, err := st.Models()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 0 {
		t.Fatalf("registry not cleaned: %+v", ms)
	}

	// the configured folder itself is refused
	if err := st.UpsertModel(store.Model{ID: "other", Path: dir, Format: "mlx"}); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteModel("other"); err == nil {
		t.Fatal("delete refused for the folder itself")
	}

	// a path outside every configured folder is refused
	otherRoot := t.TempDir()
	if err := st.UpsertModel(store.Model{ID: "outside", Path: otherRoot, Format: "mlx"}); err != nil {
		t.Fatal(err)
	}
	if err := api.DeleteModel("outside"); err == nil {
		t.Fatal("delete refused for a path outside the folders")
	}
}

func TestModelEnginesUsesEffectiveDefaultsAndOverrides(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := NewService("http://127.0.0.1:1")
	svc.SetStore(st)

	models := []store.Model{
		{ID: "mlx-model", Format: "mlx", Path: "/models/mlx-model"},
		{ID: "gguf-model", Format: "gguf", Path: "/models/gguf-model"},
		{ID: "pinned-model", Format: "mlx", Path: "/models/pinned-model"},
	}
	for _, m := range models {
		if err := st.UpsertModel(m); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetEngineKind("splash"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOverride(store.Override{
		ModelID: "pinned-model",
		Flags:   map[string]any{store.OverrideEngine: "llama-cpp"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := svc.API().ModelEngines()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"mlx-model":    "splash",
		"gguf-model":   "llama-cpp",
		"pinned-model": "llama-cpp",
	}
	for id, expected := range want {
		if got[id] != expected {
			t.Errorf("%s engine = %q, want %q", id, got[id], expected)
		}
	}
}

func TestMissingLoadPaths(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	present := filepath.Join(t.TempDir(), "draft")
	if err := os.MkdirAll(present, 0o755); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	if err := st.SetOverride(store.Override{ModelID: "m1", Flags: map[string]any{
		store.OverrideDraftPath: gone,
		"llama_mmproj":          present,
	}}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	got := s.API().MissingLoadPaths("m1")
	if len(got) != 1 || got[0] != gone {
		t.Fatalf("missing paths = %v, want only %s", got, gone)
	}
}

func TestExitApp(t *testing.T) {
	svc := NewService("http://127.0.0.1:1")
	api := svc.API()

	// exit front: no unload, the quit hook runs
	var exited bool
	svc.SetExit(func() { exited = true })
	if _, err := api.ExitApp(false); err != nil {
		t.Fatalf("ExitApp(false): %v", err)
	}
	if !exited {
		t.Fatal("exit front did not run the quit hook")
	}

	// exit complete with no process manager: the unload fails and the
	// quit hook must not run
	exited = false
	if _, err := api.ExitApp(true); err == nil {
		t.Fatal("ExitApp(true) without a process manager should fail")
	}
	if exited {
		t.Fatal("exit complete quit despite the failed unload")
	}
}

// MissingLoadPaths with nothing missing must marshal to [] over the web
// RPC, not null — the UI reads .length on the result and a null crashed
// every web Load (the desktop bridge masks nil slices as []).
func TestMissingLoadPathsEmptyNotNull(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	api := (&Service{st: st}).API()
	got := api.MissingLoadPaths("model-without-overrides")
	if got == nil {
		t.Fatal("MissingLoadPaths returned a nil slice")
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "[]" {
		t.Fatalf("MissingLoadPaths marshals to %s, want []", b)
	}
}
