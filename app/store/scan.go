package store

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	// GGUF dir: single file or HF split shards.
	entries, err := os.ReadDir(d)
	if err != nil {
		return nil
	}
	var first string
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".gguf") {
			n := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			if splitShardMatch(n) == "" {
				first = filepath.Join(d, e.Name())
				break
			}
		}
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
	m := &Model{Path: filepath.Dir(path), Format: "gguf", ID: filepath.Base(filepath.Dir(path))}
	_ = kvs
	return m
}

func dirSize(root string) int64 {
	var total int64
	filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}
