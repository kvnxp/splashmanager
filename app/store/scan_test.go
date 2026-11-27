package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanFolderFindsSymlinkedModel(t *testing.T) {
	root := t.TempDir()
	model := filepath.Join(root, "real-model")
	if err := os.MkdirAll(model, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(model, "config.json"), []byte(`{"model_type":"qwen3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "library")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(model, filepath.Join(folder, "linked-model")); err != nil {
		t.Fatal(err)
	}
	ms, err := ScanFolder(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].ID != "linked-model" {
		t.Fatalf("want the symlinked model, got %+v", ms)
	}
}

func TestScanFolderSymlinkRoot(t *testing.T) {
	root := t.TempDir()
	model := filepath.Join(root, "m")
	if err := os.MkdirAll(model, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(model, "config.json"), []byte(`{"model_type":"qwen3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(model, link); err != nil {
		t.Fatal(err)
	}
	ms, err := ScanFolder(link)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 0 {
		t.Fatalf("the root itself is a model dir, not a library: %+v", ms)
	}
}

func TestUpsertModelMovesIDToNewPath(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(Model{ID: "m", Path: "/a", Format: "mlx"}); err != nil {
		t.Fatal(err)
	}
	// the same repo reappears at another path (moved or second library): the
	// id is the registry key — the old row must go, not error.
	if err := st.UpsertModel(Model{ID: "m", Path: "/b", Format: "mlx"}); err != nil {
		t.Fatalf("upsert with same id, different path: %v", err)
	}
	ms, _ := st.Models()
	if len(ms) != 1 || ms[0].Path != "/b" {
		t.Fatalf("want one row at /b, got %+v", ms)
	}
}

func TestRemoveFolderPurgesItsModels(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.MkdirAll(a, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.AddFolder(a); err != nil {
		t.Fatal(err)
	}
	if err := st.AddFolder(b); err != nil {
		t.Fatal(err)
	}
	for _, m := range []Model{{ID: "m1", Path: filepath.Join(a, "m1")}, {ID: "m2", Path: filepath.Join(b, "m2")}} {
		if err := st.UpsertModel(m); err != nil {
			t.Fatal(err)
		}
	}
	// the same repo registered from both folders keeps only the other copy
	fs, _ := st.Folders()
	for _, f := range fs {
		if f.Path == a {
			if err := st.RemoveFolder(f.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	ms, _ := st.Models()
	if len(ms) != 1 || ms[0].Path != filepath.Join(b, "m2") {
		t.Fatalf("want only /libs/b/m2, got %+v", ms)
	}
}

func TestPruneOutside(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, m := range []Model{{ID: "keep", Path: "/libs/a/keep"}, {ID: "orphan", Path: "/gone/orphan"}} {
		if err := st.UpsertModel(m); err != nil {
			t.Fatal(err)
		}
	}
	fs := []Folder{{ID: 1, Path: "/libs/a"}}
	if err := st.PruneOutside(fs); err != nil {
		t.Fatal(err)
	}
	ms, _ := st.Models()
	if len(ms) != 1 || ms[0].ID != "keep" {
		t.Fatalf("want only keep, got %+v", ms)
	}
	// no folders configured → registry empties
	if err := st.PruneOutside(nil); err != nil {
		t.Fatal(err)
	}
	ms, _ = st.Models()
	if len(ms) != 0 {
		t.Fatalf("want empty, got %+v", ms)
	}
}
