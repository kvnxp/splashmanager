package store

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// fakeGGUF builds a minimal but valid GGUF header: magic, version 2, zero
// tensor count, one KV per entry (typed: strings, numbers, bools).
func fakeGGUF(kvs ...GGUFKV) []byte {
	b := append([]byte("GGUF"), 2, 0, 0, 0)
	var tc [4]byte
	binary.LittleEndian.PutUint32(tc[:], 0)
	b = append(b, tc[:]...)
	var kc [4]byte
	binary.LittleEndian.PutUint32(kc[:], uint32(len(kvs)))
	b = append(b, kc[:]...)
	for _, kv := range kvs {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(kv.Name)))
		b = append(b, n[:]...)
		b = append(b, kv.Name...)
		typ := uint32(8) // string
		var val []byte
		switch v := kv.Value.(type) {
		case string:
			val = []byte(v)
		case uint32:
			typ = 4 // u32
			var t [4]byte
			binary.LittleEndian.PutUint32(t[:], v)
			val = t[:]
		case uint64:
			typ = 10 // u64
			var t [8]byte
			binary.LittleEndian.PutUint64(t[:], v)
			val = t[:]
		case float64:
			typ = 6 // f32
			var t [4]byte
			binary.LittleEndian.PutUint32(t[:], uint32(v))
			val = t[:]
		case bool:
			typ = 7 // bool
			if v {
				val = []byte{1}
			} else {
				val = []byte{0}
			}
		default:
			panic("fakeGGUF: unsupported value type")
		}
		var t [4]byte
		binary.LittleEndian.PutUint32(t[:], typ)
		b = append(b, t[:]...)
		var ln [8]byte
		binary.LittleEndian.PutUint64(ln[:], uint64(len(val)))
		b = append(b, ln[:]...)
		b = append(b, val...)
	}
	return b
}

// GGUF arch params extract into the meta JSON the RAM estimator reads —
// KV bytes/token = 2 × kv_heads × key_len × bytes/elem.
func TestGGUFMetaGeometry(t *testing.T) {
	arch := "llama"
	kvs := []GGUFKV{
		{Name: "general.architecture", Value: arch},
		{Name: arch + ".block_count", Value: uint32(32)},
		{Name: arch + ".attention.head_count", Value: uint32(32)},
		{Name: arch + ".attention.head_count_kv", Value: uint32(8)},
		{Name: arch + ".attention.key_length", Value: uint32(128)},
		{Name: arch + ".attention.value_length", Value: uint32(128)},
		{Name: arch + ".context_length", Value: uint32(131072)},
	}
	var m ModelMeta
	if err := json.Unmarshal([]byte(ggufMeta(kvs)), &m); err != nil {
		t.Fatal(err)
	}
	if m.Layers != 32 || m.KVHeads != 8 || m.KeyLen != 128 || m.NativeCtx != 131072 {
		t.Fatalf("geometry: %+v", m)
	}
	if kv := 2 * m.KVHeads * m.KeyLen * 2; kv != 4096 {
		t.Fatalf("KV bytes/token at F16: %d, want 4096", kv)
	}
}

func TestMLXMemoryMetaFallback(t *testing.T) {
	mlxDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(mlxDir, "config.json"), []byte(`{
		"model_type":"llama",
		"num_hidden_layers":32,
		"num_key_value_heads":8,
		"num_attention_heads":32,
		"head_dim":128,
		"max_position_embeddings":131072
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if meta := MLXMemoryMeta(mlxDir); meta == "" {
		t.Fatal("MLX memory metadata fallback returned empty")
	}
}

func TestReadGGUFHeaderBoolAlignment(t *testing.T) {
	b := append([]byte("GGUF"), 3, 0, 0, 0)
	var count [8]byte
	binary.LittleEndian.PutUint64(count[:], 0)
	b = append(b, count[:]...)
	binary.LittleEndian.PutUint64(count[:], 2)
	b = append(b, count[:]...)

	appendKV := func(name string, typ uint32, val []byte) {
		var n [8]byte
		binary.LittleEndian.PutUint64(n[:], uint64(len(name)))
		b = append(b, n[:]...)
		b = append(b, name...)
		var t [4]byte
		binary.LittleEndian.PutUint32(t[:], typ)
		b = append(b, t[:]...)
		b = append(b, val...)
	}
	appendKV("general.bos_token_special", 7, []byte{1})
	appendKV("general.architecture", 8, appendU64String("qwen4exp"))

	path := filepath.Join(t.TempDir(), "bool-alignment.gguf")
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
	kvs, err := ReadGGUFHeader(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := ggufFamily(kvs); got != "qwen4exp" {
		t.Fatalf("family: got %q, want qwen4exp", got)
	}
}

func appendU64String(s string) []byte {
	out := make([]byte, 8+len(s))
	binary.LittleEndian.PutUint64(out[:8], uint64(len(s)))
	copy(out[8:], s)
	return out
}

func TestMLXMetaRawNestedTextConfig(t *testing.T) {
	raw := map[string]any{
		"model_type": "gemma4",
		"text_config": map[string]any{
			"num_hidden_layers":       float64(12),
			"num_attention_heads":     float64(8),
			"num_key_value_heads":     float64(2),
			"head_dim":                float64(128),
			"max_position_embeddings": float64(131072),
		},
	}
	metaJSON := mlxMetaRaw(raw)
	var meta ModelMeta
	if err := json.Unmarshal([]byte(metaJSON), &meta); err != nil {
		t.Fatalf("nested geometry: %v", err)
	}
	if meta.Layers != 12 || meta.Heads != 8 || meta.KVHeads != 2 || meta.KeyLen != 128 || meta.NativeCtx != 131072 {
		t.Fatalf("nested geometry wrong: %+v", meta)
	}
}

func TestMLXMetaRawIncomplete(t *testing.T) {
	raw := map[string]any{
		"model_type":  "custom_loop",
		"text_config": map[string]any{"hidden_size": float64(2048)},
	}
	if got := mlxMetaRaw(raw); got != "" {
		t.Fatalf("incomplete custom geometry must stay unavailable, got %s", got)
	}
}

func TestScanFolderHFHubCacheLayout(t *testing.T) {
	// ~/models/unslothStudio/hub — HF hub cache: the ggufs live in
	// models--org--repo/snapshots/<commit-hash>/ and the scanner must name
	// the model org/repo with family/quant from the gguf itself.
	root := t.TempDir()
	snap := filepath.Join(root, "hub", "models--unslothStudio--Qwen3-30B-GGUF", "snapshots", "abc123def")
	if err := os.MkdirAll(snap, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(snap, "Qwen3-30B-Q4_K_M.gguf"), fakeGGUF(GGUFKV{Name: "general.architecture", Value: "qwen3"}), 0o644); err != nil {
		t.Fatal(err)
	}
	ms, err := ScanFolder(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 {
		t.Fatalf("want 1 model, got %+v", ms)
	}
	m := ms[0]
	if m.ID != "unslothStudio/Qwen3-30B-GGUF" {
		t.Fatalf("id must be org/repo, not the commit hash: %+v", m)
	}
	if m.Family != "qwen3" || m.Quant != "Q4_K_M" {
		t.Fatalf("family/quant wrong: %+v", m)
	}
	if m.Format != "gguf" {
		t.Fatalf("format wrong: %+v", m)
	}
}

func TestScanFolderHFCacheMLXUsesRepoIDAndSkipsTokenizer(t *testing.T) {
	root := t.TempDir()
	main := filepath.Join(root, "hub", "models--org--main-model", "snapshots", "abc123")
	aux := filepath.Join(root, "hub", "models--org--audio-tokenizer", "snapshots", "def456")
	for _, dir := range []string{main, aux} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(main, "config.json"), []byte(`{"model_type":"qwen3_5","architectures":["Qwen3ForCausalLM"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(aux, "config.json"), []byte(`{"model_type":"higgs_audio_v2_tokenizer","architectures":["HiggsAudioV2TokenizerModel"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{main, aux} {
		if err := os.WriteFile(filepath.Join(dir, "model.safetensors"), []byte("weights"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	models, err := ScanFolder(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "org/main-model" || models[0].Format != "mlx" {
		t.Fatalf("models: %+v", models)
	}
}

func TestScanFolderSplitShardOnlyRepo(t *testing.T) {
	// a repo with only split shards still counts — shard 1 holds the header
	root := t.TempDir()
	snap := filepath.Join(root, "models--org--Big-Model-GGUF", "snapshots", "hash1")
	if err := os.MkdirAll(snap, 0o755); err != nil {
		t.Fatal(err)
	}
	fake := fakeGGUF(GGUFKV{Name: "general.architecture", Value: "llama"})
	for _, name := range []string{"Big-Model-Q8_0-00001-of-00003.gguf", "Big-Model-Q8_0-00002-of-00003.gguf", "Big-Model-Q8_0-00003-of-00003.gguf"} {
		if err := os.WriteFile(filepath.Join(snap, name), fake, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ms, err := ScanFolder(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 {
		t.Fatalf("split-only repo must yield 1 model, got %+v", ms)
	}
	if ms[0].ID != "org/Big-Model-GGUF" || ms[0].Quant != "Q8_0" || ms[0].Family != "llama" {
		t.Fatalf("wrong model: %+v", ms[0])
	}
}

func TestGGUFQuantFromFilename(t *testing.T) {
	cases := map[string]string{
		"Qwen3-30B-A3B-UD-Q4_K_XL.gguf": "Q4_K_XL",
		"model-Q8_0.gguf":               "Q8_0",
		"IQ4_XS.gguf":                   "IQ4_XS",
		"mistral-7b-v0.3.Q4_K_M.gguf":   "Q4_K_M",
		"Qwen3-30B-F16.gguf":            "F16",
	}
	for name, want := range cases {
		if got := ggufQuant(name, nil); got != want {
			t.Errorf("%s: want %q, got %q", name, want, got)
		}
	}
}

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

func TestReplaceFolderModelsRemovesDeletedDirectory(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	folder := t.TempDir()
	deleted := filepath.Join(folder, "deleted")
	remaining := filepath.Join(folder, "remaining")
	if err := st.ReplaceFolderModels(folder, []Model{
		{ID: "deleted", Path: deleted},
		{ID: "remaining", Path: remaining},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceFolderModels(folder, []Model{
		{ID: "remaining", Path: remaining},
	}); err != nil {
		t.Fatal(err)
	}
	ms, _ := st.Models()
	if len(ms) != 1 || ms[0].ID != "remaining" {
		t.Fatalf("deleted model remained in registry: %+v", ms)
	}
}

func TestDeleteModelsUnderPurgesMissingFolderOnly(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	if err := st.UpsertModel(Model{ID: "a-model", Path: filepath.Join(a, "m")}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(Model{ID: "b-model", Path: filepath.Join(b, "m")}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteModelsUnder(a); err != nil {
		t.Fatal(err)
	}
	ms, _ := st.Models()
	if len(ms) != 1 || ms[0].ID != "b-model" {
		t.Fatalf("purge affected another folder: %+v", ms)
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

func TestGgufMemoryMetaSplitShards(t *testing.T) {
	dir := t.TempDir()
	for i, file := range []string{"model-00001-of-00003.gguf", "model-00002-of-00003.gguf", "model-00003-of-00003.gguf"} {
		_ = i
		if err := os.WriteFile(filepath.Join(dir, file), fakeGGUF(GGUFKV{Name: "general.architecture", Value: "qwen3"}), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := GgufFileIn(dir); got == "" {
		t.Fatal("split shard not resolved")
	}
}
