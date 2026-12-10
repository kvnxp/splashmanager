package store

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ScanResult is what a folder scan found for one model directory.
// It returns Model fields; family/quant heuristics are minimal and refined
// later (the catalog of docs/models.md is a future task).

type GGUFKV struct {
	Name  string
	Value any
}

// hfHubProviderRevision returns provider and snapshot hash for HF cache paths.
func hfHubProviderRevision(path string) (string, string) {
	dir := filepath.Dir(path)
	revision := ""
	for {
		parent := filepath.Dir(dir)
		if filepath.Base(parent) == "snapshots" {
			revision = filepath.Base(dir)
			break
		}
		if parent == dir {
			break
		}
		dir = parent
	}
	if hfHubRepoID(path) == "" {
		return "", ""
	}
	return "huggingface", revision
}

// Read the header key/value pairs of a GGUF file (the metadata Splash reads
// with a few range requests; we read the head directly). Scalar KVs are
// collected; array KVs are skipped (string arrays read through, scalar
// arrays seeked past) so the architecture params are found wherever the
// writer put them. Magic: <4s I I (version, tensor_count, kv_count).
func ReadGGUFHeader(path string) ([]GGUFKV, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	br := bufio.NewReader(f)

	var magic [4]byte
	if _, err := io.ReadFull(br, magic[:]); err != nil {
		return nil, err
	}
	if string(magic[:]) != "GGUF" {
		return nil, fmt.Errorf("not a GGUF file: %s", path)
	}
	var u32 [4]byte
	if _, err := io.ReadFull(br, u32[:]); err != nil {
		return nil, err
	}
	version := binary.LittleEndian.Uint32(u32[:])
	if version < 2 {
		return nil, fmt.Errorf("unsupported GGUF version %d", version)
	}

	var u64 [8]byte
	readU32 := func() (uint32, error) {
		if _, err := io.ReadFull(br, u32[:]); err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint32(u32[:]), nil
	}
	readU64 := func() (uint64, error) {
		if _, err := io.ReadFull(br, u64[:]); err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint64(u64[:]), nil
	}
	// v2 counts (tensor_count, kv_count) are u32; v3 widened them to u64 —
	// reading v3 counts as u32 desaligns the reader (kv_count reads the
	// upper half of tensor_count and comes out 0)
	readCount := func() (uint64, error) {
		if version >= 3 {
			return readU64()
		}
		v, err := readU32()
		return uint64(v), err
	}
	if _, err := readCount(); err != nil { // tensor count, unused
		return nil, err
	}
	kvCount, err := readCount()
	if err != nil {
		return nil, err
	}
	readStr := func() (string, error) {
		n, err := readU64()
		if err != nil {
			return "", err
		}
		if n > 1<<20 {
			return "", fmt.Errorf("gguf string too long: %d", n)
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(br, b); err != nil {
			return "", err
		}
		return string(b), nil
	}

	const (
		ggufTypeU8 = iota
		ggufTypeI8
		ggufTypeU16
		ggufTypeI16
		ggufTypeU32
		ggufTypeI32
		ggufTypeF32
		ggufTypeBool
		ggufTypeStr
		ggufTypeArr
		ggufTypeU64
		ggufTypeI64
		ggufTypeF64
	)
	kvSize := map[uint32]int{ggufTypeU8: 1, ggufTypeI8: 1, ggufTypeU16: 2, ggufTypeI16: 2, ggufTypeU32: 4, ggufTypeI32: 4, ggufTypeF32: 4, ggufTypeBool: 1, ggufTypeU64: 8, ggufTypeI64: 8, ggufTypeF64: 8}

	var kvs []GGUFKV
	for i := uint64(0); i < kvCount; i++ {
		key, err := readStr()
		if err != nil {
			return kvs, err
		}
		typ, err := readU32()
		if err != nil {
			return kvs, err
		}
		switch typ {
		case ggufTypeStr:
			v, err := readStr()
			if err != nil {
				return kvs, err
			}
			kvs = append(kvs, GGUFKV{key, v})
		case ggufTypeU32:
			v, err := readU32()
			if err != nil {
				return kvs, err
			}
			kvs = append(kvs, GGUFKV{key, v})
		case ggufTypeU64:
			v, err := readU64()
			if err != nil {
				return kvs, err
			}
			kvs = append(kvs, GGUFKV{key, v})
		case ggufTypeF32:
			v, err := readU32()
			if err != nil {
				return kvs, err
			}
			kvs = append(kvs, GGUFKV{key, float64(v)})
		case ggufTypeF64:
			v, err := readU64()
			if err != nil {
				return kvs, err
			}
			kvs = append(kvs, GGUFKV{key, float64(v)})
		case ggufTypeBool:
			var v [1]byte
			if _, err := io.ReadFull(br, v[:]); err != nil {
				return kvs, err
			}
			kvs = append(kvs, GGUFKV{key, v[0] != 0})
		case ggufTypeArr:
			// skip the array: string elements read through (tokenizer
			// vocabularies), scalar elements seeked past
			elemType, err := readU32()
			if err != nil {
				return kvs, err
			}
			count, err := readU64()
			if err != nil {
				return kvs, err
			}
			switch elemType {
			case ggufTypeStr:
				for j := uint64(0); j < count; j++ {
					if _, err := readStr(); err != nil {
						return kvs, err
					}
				}
			case ggufTypeArr:
				return kvs, nil // nested arrays: stop, enough collected
			default:
				sz, ok := kvSize[elemType]
				if !ok {
					return kvs, fmt.Errorf("gguf: unknown array elem type %d", elemType)
				}
				if _, err := br.Discard(int(count) * sz); err != nil {
					return kvs, err
				}
			}
		default:
			sz, ok := kvSize[typ]
			if !ok {
				return kvs, fmt.Errorf("gguf: unknown type %d", typ)
			}
			if _, err := br.Discard(sz); err != nil {
				return kvs, err
			}
		}
	}
	return kvs, nil
}

// MLXConfig is the subset of config.json Splash's MLX targets have.
type MLXConfig struct {
	ModelType     string   `json:"model_type"`
	Architectures []string `json:"architectures"`
	Quantization  *struct {
		Bits  int     `json:"bits"`
		Group float64 `json:"group_size"`
	} `json:"quantization"`
	NumHiddenLayers       int `json:"num_hidden_layers"`
	NumKeyValueHeads      int `json:"num_key_value_heads"`
	NumAttentionHeads     int `json:"num_attention_heads"`
	HeadDim               int `json:"head_dim"`
	HiddenSize            int `json:"hidden_size"`
	MaxPositionEmbeddings int `json:"max_position_embeddings"`
}

// ModelMeta is the architecture geometry the RAM estimator needs: the KV
// cache costs ≈ 2 (K+V) × kv_heads × key_len × bytes/elem per token, scaled
// by layers and sequences.
type ModelMeta struct {
	Layers    int64 `json:"layers"`
	Heads     int64 `json:"heads"`
	KVHeads   int64 `json:"kv_heads"`
	KeyLen    int64 `json:"key_len"`
	ValueLen  int64 `json:"value_len"`
	NativeCtx int64 `json:"native_ctx"`
}

// ggufNum reads one numeric KV from the header (u32/u64/f32/f64/bool all
// normalize to int64).
func ggufNum(kvs []GGUFKV, name string) int64 {
	for _, kv := range kvs {
		if kv.Name != name {
			continue
		}
		switch v := kv.Value.(type) {
		case uint32:
			return int64(v)
		case uint64:
			return int64(v)
		case float64:
			return int64(v)
		case bool:
			if v {
				return 1
			}
			return 0
		}
	}
	return 0
}

// ggufMeta extracts the architecture geometry from the GGUF header KVs
// (namespaced by general.architecture) as the model's meta JSON.
func ggufMeta(kvs []GGUFKV) string {
	arch := ggufFamily(kvs)
	if arch == "" {
		return ""
	}
	m := ModelMeta{
		Layers:    ggufNum(kvs, arch+".block_count"),
		Heads:     ggufNum(kvs, arch+".attention.head_count"),
		KVHeads:   ggufNum(kvs, arch+".attention.head_count_kv"),
		KeyLen:    ggufNum(kvs, arch+".attention.key_length"),
		ValueLen:  ggufNum(kvs, arch+".attention.value_length"),
		NativeCtx: ggufNum(kvs, arch+".context_length"),
	}
	if m.KVHeads == 0 {
		m.KVHeads = m.Heads // MHA: one KV head per attention head
	}
	if m.KeyLen == 0 {
		m.KeyLen = m.ValueLen
	}
	if m.Layers == 0 || m.KVHeads == 0 || m.KeyLen == 0 {
		return "" // incomplete geometry — no estimate
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

// mlxMeta extracts the same geometry from an MLX config.json.
func mlxMeta(c MLXConfig) string {
	kvHeads := c.NumKeyValueHeads
	if kvHeads == 0 {
		kvHeads = c.NumAttentionHeads
	}
	keyLen := c.HeadDim
	if keyLen == 0 && c.NumAttentionHeads > 0 {
		keyLen = c.HiddenSize / c.NumAttentionHeads
	}
	if c.NumHiddenLayers == 0 || kvHeads == 0 || keyLen == 0 {
		return ""
	}
	b, err := json.Marshal(ModelMeta{
		Layers:    int64(c.NumHiddenLayers),
		Heads:     int64(c.NumAttentionHeads),
		KVHeads:   int64(kvHeads),
		KeyLen:    int64(keyLen),
		ValueLen:  int64(keyLen),
		NativeCtx: int64(c.MaxPositionEmbeddings),
	})
	if err != nil {
		return ""
	}
	return string(b)
}

// mlxMetaRaw finds architecture geometry in top-level or nested MLX config
// blocks (for example text_config). It is intentionally tolerant of aliases
// used by newer model families, but refuses incomplete geometry.
func mlxMetaRaw(raw map[string]any) string {
	getInt := func(m map[string]any, keys ...string) int64 {
		for _, key := range keys {
			switch v := m[key].(type) {
			case float64:
				if v > 0 {
					return int64(v)
				}
			case float32:
				if v > 0 {
					return int64(v)
				}
			case int:
				if v > 0 {
					return int64(v)
				}
			case int64:
				if v > 0 {
					return v
				}
			case json.Number:
				if n, err := v.Int64(); err == nil && n > 0 {
					return n
				}
			}
		}
		return 0
	}

	var visit func(map[string]any) ModelMeta
	visit = func(m map[string]any) ModelMeta {
		layers := getInt(m, "num_hidden_layers", "n_layer", "num_layers")
		heads := getInt(m, "num_attention_heads", "n_head", "num_heads")
		kvHeads := getInt(m, "num_key_value_heads", "n_kv_head", "num_kv_heads")
		keyLen := getInt(m, "head_dim", "attention_head_dim")
		hidden := getInt(m, "hidden_size", "d_model", "n_embd")
		if kvHeads == 0 {
			kvHeads = heads
		}
		if keyLen == 0 && heads > 0 && hidden > 0 {
			keyLen = hidden / heads
		}
		nativeCtx := getInt(m, "max_position_embeddings", "max_seq_len", "context_length", "n_ctx")
		meta := ModelMeta{Layers: layers, Heads: heads, KVHeads: kvHeads, KeyLen: keyLen, ValueLen: keyLen, NativeCtx: nativeCtx}
		if meta.Layers > 0 && meta.KVHeads > 0 && meta.KeyLen > 0 {
			return meta
		}
		for _, value := range m {
			child, ok := value.(map[string]any)
			if !ok {
				continue
			}
			if found := visit(child); found.Layers > 0 && found.KVHeads > 0 && found.KeyLen > 0 {
				return found
			}
		}
		return ModelMeta{}
	}
	meta := visit(raw)
	if meta.Layers == 0 || meta.KVHeads == 0 || meta.KeyLen == 0 {
		return ""
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return ""
	}
	return string(b)
}

// ScanFolder walks one configured folder and returns the models it holds.
// Layouts supported: a model per subdirectory (MLX config.json or GGUF files,
// including HF split GGUF -0000K-of-0000N), or GGUF files directly in the
// folder. The walk is recursive: model repos often live in nested
// subdirectories (e.g. <folder>/<publisher>/<model>/config.json).
func ScanFolder(folder string) ([]Model, error) {
	var models []Model
	seen := map[string]bool{} // dedupe split-shard groups by their dir
	// walk recurses with ReadDir+Stat (not filepath.WalkDir) so symlinked
	// model directories are followed — HF setups commonly symlink repos in.
	var walk func(dir string)
	walk = func(dir string) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return // skip unreadable folders
		}
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			fi, err := os.Stat(p) // Stat, not Lstat: follow symlinks
			if err != nil {
				continue
			}
			if fi.IsDir() {
				// HF hub cache internals hold blobs/refs, not models
				if e.Name() == "blobs" || e.Name() == "refs" {
					continue
				}
				if p != folder && looksLikeModelDir(p) {
					if !seen[p] {
						seen[p] = true
						if m := inspectDir(p); m != nil {
							models = append(models, *m)
						}
					}
					continue // don't descend into a model dir
				}
				walk(p)
				continue
			}
			if !strings.EqualFold(filepath.Ext(p), ".gguf") {
				continue
			}
			baseName := strings.ToLower(filepath.Base(p))
			if strings.Contains(baseName, "mmproj") || strings.Contains(baseName, "imatrix") {
				continue
			}
			// HF split shards -0000K-of-0000N: only the first is a model.
			base := strings.TrimSuffix(filepath.Base(p), ".gguf")
			if SplitShardMatch(base) != "" {
				continue
			}
			if m := inspectGGUF(p); m != nil {
				models = append(models, *m)
			}
		}
	}
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", folder)
	}
	walk(folder)
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

// looksLikeModelDir reports whether the directory holds a model: an MLX
// config.json or a GGUF file (first level only).
func looksLikeModelDir(d string) bool {
	if _, err := os.Stat(filepath.Join(d, "config.json")); err == nil {
		return true
	}
	entries, err := os.ReadDir(d)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".gguf") {
			continue
		}
		name := strings.ToLower(e.Name())
		if !strings.Contains(name, "mmproj") && !strings.Contains(name, "imatrix") {
			return true
		}
	}
	return false
}

// splitShardMatch reports the shard index part of "x-0000K-of-0000N", if any.
func SplitShardMatch(base string) string {
	i := strings.LastIndex(base, "-0000")
	if i >= 0 && strings.Contains(base[i:], "-of-") {
		return base[i:]
	}
	return ""
}

// GgufFileIn picks the GGUF file a serving engine should load from a model
// directory: a standalone gguf first, else the first split shard (llama.cpp
// auto-loads the remaining shards). "" when the dir has no gguf.
func GgufFileIn(d string) string {
	entries, err := os.ReadDir(d)
	if err != nil {
		return ""
	}
	firstShard := ""
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".gguf") {
			n := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			if SplitShardMatch(n) == "" {
				return filepath.Join(d, e.Name())
			}
			if firstShard == "" {
				firstShard = filepath.Join(d, e.Name())
			}
		}
	}
	return firstShard
}

// GgufMemoryMeta rebuilds the estimator geometry from a GGUF file when an
// existing registry row predates the meta column or has not been rescanned.
func GgufMemoryMeta(d string) string {
	f := GgufFileIn(d)
	if f == "" {
		return ""
	}
	kvs, err := ReadGGUFHeader(f)
	if err != nil {
		return ""
	}
	return ggufMeta(kvs)
}

// MLXMemoryMeta rebuilds the estimator geometry from config.json when an
// existing registry row predates the meta column or has not been rescanned.
func MLXMemoryMeta(d string) string {
	f, err := os.Open(filepath.Join(d, "config.json"))
	if err != nil {
		return ""
	}
	defer f.Close()
	var raw map[string]any
	dec := json.NewDecoder(f)
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return ""
	}
	var c MLXConfig
	if b, err := json.Marshal(raw); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if meta := mlxMetaRaw(raw); meta != "" {
		return meta
	}
	return mlxMeta(c)
}

func inspectDir(d string) *Model {
	name := filepath.Base(d)
	if cfg, err := os.Open(filepath.Join(d, "config.json")); err == nil {
		dec := json.NewDecoder(cfg)
		dec.UseNumber()
		var raw map[string]any
		err = dec.Decode(&raw)
		cfg.Close()
		var c MLXConfig
		if b, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(b, &c)
		}
		meta := mlxMetaRaw(raw)
		if meta == "" {
			meta = mlxMeta(c)
		}
		if err == nil && !auxiliaryMLXConfig(c) {
			size := dirSize(d)
			id := hfHubRepoID(filepath.Join(d, "config.json"))
			if id == "" {
				id = name
			}
			quant := ""
			if c.Quantization != nil {
				quant = fmt.Sprintf("%d-bit", c.Quantization.Bits)
			}
			provider, revision := hfHubProviderRevision(filepath.Join(d, "config.json"))
			return &Model{ID: id, Family: c.ModelType, Quant: quant, Path: d, Size: size, Format: "mlx", Meta: meta, Provider: provider, Revision: revision}
		}
	}
	// GGUF dir: single file, HF split shards (-0000K-of-0000N), or both.
	// Prefer a standalone gguf; a repo with only split shards still counts —
	// shard 1 carries the header metadata.
	entries, err := os.ReadDir(d)
	if err != nil {
		return nil
	}

	first := ""
	firstShard := ""
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".gguf") {
			n := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			if SplitShardMatch(n) == "" {
				first = filepath.Join(d, e.Name())
				break
			}
			if firstShard == "" {
				firstShard = filepath.Join(d, e.Name())
			}
		}
	}
	if first == "" {
		first = firstShard
	}
	if first == "" {
		return nil
	}
	return inspectGGUF(first)
}

func auxiliaryMLXConfig(c MLXConfig) bool {
	if strings.Contains(strings.ToLower(c.ModelType), "tokenizer") {
		return true
	}
	for _, arch := range c.Architectures {
		lower := strings.ToLower(arch)
		if strings.Contains(lower, "tokenizer") || strings.Contains(lower, "audioencoder") {
			return true
		}
	}
	return false
}

func inspectGGUF(path string) *Model {
	kvs, err := ReadGGUFHeader(path)
	if err != nil {
		return nil
	}
	id := hfHubRepoID(path)
	if id == "" {
		id = filepath.Base(filepath.Dir(path))
	}
	if id == "" {
		id = strings.TrimSuffix(filepath.Base(path), ".gguf")
	}
	provider, revision := hfHubProviderRevision(path)
	m := &Model{Path: filepath.Dir(path), Format: "gguf", ID: id, Family: ggufFamily(kvs), Quant: ggufQuant(path, kvs), Size: dirSize(filepath.Dir(path)), Meta: ggufMeta(kvs), Provider: provider, Revision: revision}
	return m
}

// hfHubRepoID walks up from a gguf path looking for the HF hub cache repo
// dir ("models--org--repo") and returns "org/repo" — the meaningful name for
// snapshot dirs whose own basename is a commit hash. Empty when absent.
func hfHubRepoID(path string) string {
	dir := filepath.Dir(path)
	for {
		base := filepath.Base(dir)
		if strings.HasPrefix(base, "models--") {
			name := strings.TrimPrefix(base, "models--")
			if org, repo, ok := strings.Cut(name, "--"); ok && org != "" && repo != "" {
				return org + "/" + repo
			}
			return name
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// ggufFamily reads the model family from the header's general.architecture.
func ggufFamily(kvs []GGUFKV) string {
	for _, kv := range kvs {
		if kv.Name == "general.architecture" {
			if s, ok := kv.Value.(string); ok {
				return s
			}
		}
	}
	return ""
}

var ggufQuantRe = regexp.MustCompile(`(?i)(?:^|[-_.])(iq[0-9]_[a-z0-9]{2,4}|q[0-9](?:_[a-z0-9]+)+|bf16|f16|f32|q[0-9])(?:$|[-_.])`)

// ggufFileTypes maps the GGUF header's general.file_type enum (llama.cpp
// LLAMA_FTYPE) to its quant label, used when the filename carries none.
var ggufFileTypes = map[uint32]string{
	0: "F32", 1: "F16", 2: "Q4_0", 3: "Q4_1", 7: "Q8_0",
	8: "Q5_0", 9: "Q5_1", 10: "Q2_K", 11: "Q3_K_S", 12: "Q3_K_M",
	13: "Q3_K_L", 14: "Q4_K_S", 15: "Q4_K_M", 16: "Q5_K_S", 17: "Q5_K_M",
	18: "Q6_K", 19: "IQ2_XXS", 20: "IQ2_XS", 21: "Q2_K_S", 22: "IQ3_XXS",
	23: "IQ3_XS", 24: "IQ3_S", 25: "IQ3_M", 26: "IQ4_XS", 27: "IQ4_NL",
}

// ggufQuant derives the quant label: the filename token first (Q4_K_M,
// IQ4_XS, … — the way unsloth and most publishers name ggufs), else the
// header's general.file_type enum.
func ggufQuant(path string, kvs []GGUFKV) string {
	if m := ggufQuantRe.FindStringSubmatch(filepath.Base(path)); m != nil {
		return strings.ToUpper(m[1])
	}
	for _, kv := range kvs {
		if kv.Name == "general.file_type" {
			if v, ok := kv.Value.(uint32); ok {
				return ggufFileTypes[v]
			}
		}
	}
	return ""
}

func dirSize(root string) int64 {
	var total int64
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		// HF hub snapshots hold symlinks into blobs/ — follow them (Stat,
		// not the entry's Lstat) so the size is the real model size, not
		// the link's few bytes
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			total += fi.Size()
		}
		return nil
	})
	return total
}
