package store

import (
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

// Read the header key/value pairs of a GGUF file (the metadata Splash reads
// with a few range requests; we read the head directly). Returns the KVs up
// to a sane limit. Magic: <4s I I (version, tensor_count, kv_count).
func ReadGGUFHeader(path string) ([]GGUFKV, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return nil, err
	}
	if string(magic[:]) != "GGUF" {
		return nil, fmt.Errorf("not a GGUF file: %s", path)
	}
	var u32 [4]byte
	if _, err := io.ReadFull(f, u32[:]); err != nil {
		return nil, err
	}
	version := binary.LittleEndian.Uint32(u32[:])
	if version < 2 {
		return nil, fmt.Errorf("unsupported GGUF version %d", version)
	}
	if _, err := io.ReadFull(f, u32[:]); err != nil {
		return nil, err
	}
	binary.LittleEndian.Uint32(u32[:]) // tensor count, unused
	if _, err := io.ReadFull(f, u32[:]); err != nil {
		return nil, err
	}
	kvCount := binary.LittleEndian.Uint32(u32[:])

	var u64 [8]byte
	readU32 := func() (uint32, error) {
		if _, err := io.ReadFull(f, u32[:]); err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint32(u32[:]), nil
	}
	readU64 := func() (uint64, error) {
		if _, err := io.ReadFull(f, u64[:]); err != nil {
			return 0, err
		}
		return binary.LittleEndian.Uint64(u64[:]), nil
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
		if _, err := io.ReadFull(f, b); err != nil {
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
	for i := uint32(0); i < kvCount; i++ {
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
			v, err := readU32()
			if err != nil {
				return kvs, err
			}
			kvs = append(kvs, GGUFKV{key, v != 0})
		case ggufTypeArr:
			// skip arrays: elem type + count + bytes
			if _, err := readU32(); err != nil { // elem type
				return kvs, err
			}
			if _, err := readU64(); err != nil { // count
				return kvs, err
			}
			return kvs, nil // stop at first array; enough for identification
		default:
			sz, ok := kvSize[typ]
			if !ok {
				return kvs, fmt.Errorf("gguf: unknown type %d", typ)
			}
			if _, err := f.Seek(int64(sz), io.SeekCurrent); err != nil {
				return kvs, err
			}
		}
	}
	return kvs, nil
}

// MLXConfig is the subset of config.json Splash's MLX targets have.
type MLXConfig struct {
	ModelType        string `json:"model_type"`
	Quantization     *struct {
		Bits  int     `json:"bits"`
		Group float64 `json:"group_size"`
	} `json:"quantization"`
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
			// HF split shards -0000K-of-0000N: only the first is a model.
			base := strings.TrimSuffix(filepath.Base(p), ".gguf")
			if splitShardMatch(base) != "" {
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
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".gguf") {
			return true
		}
	}
	return false
}

// splitShardMatch reports the shard index part of "x-0000K-of-0000N", if any.
func splitShardMatch(base string) string {
	i := strings.LastIndex(base, "-0000")
	if i >= 0 && strings.Contains(base[i:], "-of-") {
		return base[i:]
	}
	return ""
}

func inspectDir(d string) *Model {
	name := filepath.Base(d)
	if cfg, err := os.Open(filepath.Join(d, "config.json")); err == nil {
		var c MLXConfig
		err := json.NewDecoder(cfg).Decode(&c)
		cfg.Close()
		if err == nil {
			size := dirSize(d)
			quant := ""
			if c.Quantization != nil {
				quant = fmt.Sprintf("%d-bit", c.Quantization.Bits)
			}
			return &Model{ID: name, Family: c.ModelType, Quant: quant, Path: d, Size: size, Format: "mlx"}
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
			if splitShardMatch(n) == "" {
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
	m := &Model{Path: filepath.Dir(path), Format: "gguf", ID: id, Family: ggufFamily(kvs), Quant: ggufQuant(path, kvs), Size: dirSize(filepath.Dir(path))}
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
