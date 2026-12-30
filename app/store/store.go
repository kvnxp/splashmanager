// Package store holds SplashManager's SQLite database: folders, models,
// settings (KV) and per-model serve overrides. Created at the app data dir
// on first run.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Folder is one configured model directory.
type Folder struct {
	ID      int64  `json:"id"`
	Path    string `json:"path"`
	Default bool   `json:"default"`
}

// Model is one model known to the app (scanned from disk).
type Model struct {
	ID              string `json:"id"` // canonical name (folder name or repo id)
	Family          string `json:"family"`
	Quant           string `json:"quant"`
	Path            string `json:"path"`
	Size            int64  `json:"size"`
	Format          string `json:"format"` // mlx | gguf
	Scanned         int64  `json:"scanned_ms"`
	Served          bool   `json:"served"`
	Meta            string `json:"meta"`               // JSON geometry: layers, kv_heads, heads, key_len, value_len, native_ctx
	Provider        string `json:"provider,omitempty"` // huggingface | modelscope | ""
	Revision        string `json:"revision,omitempty"` // provider revision/commit checked locally
	UpdateAvailable bool   `json:"update_available,omitempty"`
	Manifest        string `json:"-"` // ModelScope file manifest JSON (internal)
}

// Override is a per-model serve option set, stored as JSON flags.
type Override struct {
	ModelID string         `json:"model_id"`
	Flags   map[string]any `json:"flags"`
}

// APIConfig is the embedded relay's settings as the UI sees them.
type APIConfig struct {
	Port     int    `json:"port"`
	HasKey   bool   `json:"has_key"`
	Key      string `json:"key"`
	Disabled bool   `json:"disabled"` // api_key_disabled = "1": auth off, key stored
}

// known override keys (mapped to serve flags when launching the server).
const (
	OverrideMaxContext    = "max_context"             // int tokens or "auto" → positional MAX_CONTEXT
	OverrideExpertMem     = "expert_memory"           // → --expert-memory
	OverridePleMem        = "ple_memory"              // → --ple-memory
	OverrideIdleRelease   = "idle_release"            // → --idle-release
	OverrideKVFormat      = "kv_format"               // → --kv-format
	OverrideStateFormat   = "state_format"            // → --state-format
	OverrideCachedStates  = "cached_states"           // → --cached-states
	OverrideActivations   = "activations"             // → --activations
	OverrideMaxConcurrent = "max_concurrent_requests" // → --max-concurrent-requests
	OverrideSparseKVMem   = "sparse_kv_memory"        // → --sparse-kv-memory
	OverrideVerifyRows    = "verify_rows"             // → --verify-rows
	OverrideDraftPath     = "draft_path"              // → --draft-model (local DFlash2 draft dir)
	OverrideEngine        = "engine"                  // → engine kind (splash | mlx-serve | llama-cpp)
	OverrideSplashMmproj  = "splash_mmproj"           // → --mmproj (Splash GGUF vision projector file)
	OverrideLlamaRunner   = "llama_runner"            // → custom llama.cpp runner id
	OverrideModelType     = "model_type"              // → model type tag (llm | vlm | embeddings)
)

// model type tags the UI can attach to a model; they steer engine flags
// (an mlx-serve pure LLM runs with the vision encoder disabled).
const (
	ModelTypeLLM        = "llm"
	ModelTypeVLM        = "vlm"
	ModelTypeEmbeddings = "embeddings"
)

// EngineKindSetting is the general default engine kind written by
// Settings → Engine ("" → the default, "splash").
const EngineKindSetting = "engine_kind"

// EngineKind returns the general default engine kind ("" → the default).
func (s *Store) EngineKind() string {
	v, err := s.GetSetting(EngineKindSetting)
	if err != nil || v == "" {
		return ""
	}
	return v
}

// SetEngineKind persists the general default engine kind.
func (s *Store) SetEngineKind(kind string) error {
	return s.SetSetting(EngineKindSetting, kind)
}

// MLXOptionsSetting holds the mlx-serve engine-level options (memory, GPU,
// runtime) as a JSON string map — Settings → Engine → MLX-serve.
const MLXOptionsSetting = "mlx_options"

// MLXOptions returns the mlx-serve engine options map ({} when unset).
func (s *Store) MLXOptions() map[string]string {
	out := map[string]string{}
	v, err := s.GetSetting(MLXOptionsSetting)
	if err != nil || v == "" {
		return out
	}
	_ = json.Unmarshal([]byte(v), &out)
	return out
}

// SetMLXOptions persists the mlx-serve engine options map.
func (s *Store) SetMLXOptions(o map[string]string) error {
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return s.SetSetting(MLXOptionsSetting, string(b))
}

// LlamaOptionsSetting holds the llama.cpp engine-level options as a JSON
// string map — Settings → Engine → llama.cpp.
const LlamaOptionsSetting = "llama_options"

// LlamaOptions returns the llama.cpp engine options map ({} when unset).
func (s *Store) LlamaOptions() map[string]string {
	out := map[string]string{}
	v, err := s.GetSetting(LlamaOptionsSetting)
	if err != nil || v == "" {
		return out
	}
	_ = json.Unmarshal([]byte(v), &out)
	return out
}

// SetLlamaOptions persists the llama.cpp engine options map.
func (s *Store) SetLlamaOptions(o map[string]string) error {
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return s.SetSetting(LlamaOptionsSetting, string(b))
}

// LlamaRunnerSetting holds the general llama.cpp runner override.
// Empty means the app-managed "current" llama.cpp build.
const LlamaRunnerSetting = "llama_runner"

func (s *Store) LlamaRunner() string {
	v, err := s.GetSetting(LlamaRunnerSetting)
	if err != nil {
		return ""
	}
	return v
}

func (s *Store) SetLlamaRunner(runnerID string) error {
	return s.SetSetting(LlamaRunnerSetting, runnerID)
}

// EngineAutoUpdateSetting persists whether auto-update checks run on startup.
const EngineAutoUpdateSetting = "engine_autoupdate"

// AutoUpdateEngine reports whether auto-update checks run on startup
// (defaults to "on").
func (s *Store) AutoUpdateEngine() bool {
	v, err := s.GetSetting(EngineAutoUpdateSetting)
	if err != nil || v == "" {
		return true
	}
	return v == "on"
}

// SetAutoUpdateEngine persists whether auto-update checks run on startup.
func (s *Store) SetAutoUpdateEngine(on bool) error {
	if on {
		return s.SetSetting(EngineAutoUpdateSetting, "on")
	}
	return s.SetSetting(EngineAutoUpdateSetting, "off")
}

// general launch options (Settings → General), stored as one JSON KV under
// meta.key "launch_options". Values are plain CLI strings.
const LaunchOptionsKey = "launch_options"

// GetLaunchOptions returns the general launch options.
func (s *Store) GetLaunchOptions() (map[string]string, error) {
	raw, err := s.GetSetting(LaunchOptionsKey)
	if err != nil || raw == "" {
		return map[string]string{}, err
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]string{}, err
	}
	return out, nil
}

// SetLaunchOptions replaces the general launch options.
func (s *Store) SetLaunchOptions(opts map[string]string) error {
	if opts == nil {
		opts = map[string]string{}
	}
	raw, err := json.Marshal(opts)
	if err != nil {
		return err
	}
	return s.SetSetting(LaunchOptionsKey, string(raw))
}

// Store wraps the SQLite database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// migrate the pre-~/splashmanager database if it has not moved yet
	dbPath := filepath.Join(dir, "splashmanager.db")
	if _, err := os.Stat(dbPath); err != nil {
		legacy := filepath.Join(legacyDir(), "splashmanager.db")
		if _, err := os.Stat(legacy); err == nil {
			for _, suffix := range []string{"", "-wal", "-shm"} {
				_ = os.Rename(legacy+suffix, dbPath+suffix)
			}
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "splashmanager.db")+"?_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
create table if not exists meta (key text primary key, value text not null);
create table if not exists folders (
  id integer primary key autoincrement,
  path text not null unique,
  is_default integer not null default 0
);
create table if not exists models (
  id text primary key,
  family text not null default '',
  quant text not null default '',
  path text not null unique,
  size integer not null default 0,
  format text not null default '',
  scanned integer not null default 0,
  served integer not null default 0,
  meta text not null default ''
);
create table if not exists overrides (
  model_id text primary key,
  flags text not null default '{}'
);
	create table if not exists profiles (
  id text primary key,
  name text not null,
  fields text not null default '{}'
);
`)
	if err != nil {
		return err
	}
	return s.ensureColumns()
}

// ensureColumns adds columns newer app versions read but older databases
// lack — pragma table_info per table, alter once, idempotent on every open.
func (s *Store) ensureColumns() error {
	rows, err := s.db.Query(`pragma table_info(models)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	hasMeta := false
	hasProvider, hasRevision, hasUpdate, hasManifest := false, false, false, false
	for rows.Next() {
		var cid int
		var name string
		var typ string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == "meta" {
			hasMeta = true
		}
		if name == "provider" {
			hasProvider = true
		}
		if name == "revision" {
			hasRevision = true
		}
		if name == "update_available" {
			hasUpdate = true
		}
		if name == "manifest" {
			hasManifest = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !hasMeta {
		if _, err := s.db.Exec(`alter table models add column meta text not null default ''`); err != nil {
			return err
		}
	}
	if !hasProvider {
		if _, err := s.db.Exec(`alter table models add column provider text not null default ''`); err != nil {
			return err
		}
	}
	if !hasRevision {
		if _, err := s.db.Exec(`alter table models add column revision text not null default ''`); err != nil {
			return err
		}
	}
	if !hasUpdate {
		if _, err := s.db.Exec(`alter table models add column update_available integer not null default 0`); err != nil {
			return err
		}
	}
	if !hasManifest {
		if _, err := s.db.Exec(`alter table models add column manifest text not null default ''`); err != nil {
			return err
		}
	}
	return nil
}

// DataDir returns the app data dir: ~/splashmanager — everything the app
// stores lives there (database, model folders, HF download cache, engine
// SSD cache).
func DataDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "splashmanager")
}

// legacyDir is where releases before the ~/splashmanager layout kept the
// database. Open migrates it once.
func legacyDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "SplashManager")
}

// ---- settings (KV) ----

func (s *Store) GetSetting(key string) (string, error) {
	var v string
	err := s.db.QueryRow("select value from meta where key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec("insert into meta (key, value) values (?, ?) on conflict(key) do update set value = excluded.value", key, value)
	return err
}

// ---- folders ----

func (s *Store) Folders() ([]Folder, error) {
	rows, err := s.db.Query("select id, path, is_default from folders order by is_default desc, path")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Folder
	for rows.Next() {
		var f Folder
		var def int
		if err := rows.Scan(&f.ID, &f.Path, &def); err != nil {
			return nil, err
		}
		f.Default = def != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetModelRevisionProvider records provider metadata after a download/check.
func (s *Store) SetModelRevisionProvider(modelID, provider, revision string) error {
	_, err := s.db.Exec("update models set provider=?, revision=?, update_available=0 where id=?", provider, revision, modelID)
	return err
}

// SetModelRevisionManifest stamps provider+revision+file manifest in
// one go (ModelScope models, whose revision is the manifest digest).
func (s *Store) SetModelRevisionManifest(modelID, provider, revision, manifest string) error {
	_, err := s.db.Exec("update models set provider=?, revision=?, manifest=?, update_available=0 where id=?", provider, revision, manifest, modelID)
	return err
}

// SetModelUpdate marks whether a provider-backed model has an update.
func (s *Store) SetModelUpdate(modelID string, available bool) error {
	_, err := s.db.Exec("update models set update_available=? where id=?", servedInt(available), modelID)
	return err
}

func (s *Store) AddFolder(path string) error {
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		return fmt.Errorf("not a directory: %s", path)
	}
	_, err := s.db.Exec("insert or ignore into folders (path) values (?)", path)
	return err
}

// RemoveFolder deletes the folder from the config and purges the models
// scanned under it (their files on disk are untouched).
func (s *Store) RemoveFolder(id int64) error {
	var path string
	if err := s.db.QueryRow("select path from folders where id = ?", id).Scan(&path); err != nil {
		return err
	}
	if _, err := s.db.Exec("delete from models where path = ? or path like ? || '/%'", path, path); err != nil {
		return err
	}
	_, err := s.db.Exec("delete from folders where id = ?", id)
	return err
}

func (s *Store) SetDefaultFolder(id int64) error {
	if _, err := s.db.Exec("update folders set is_default = 0"); err != nil {
		return err
	}
	_, err := s.db.Exec("update folders set is_default = 1 where id = ?", id)
	return err
}

// PruneOutside deletes registry models that no longer live under any
// configured folder (folders removed before the purge fix leave orphans
// behind; every ScanAll cleans them up).
func (s *Store) PruneOutside(folders []Folder) error {
	if len(folders) == 0 {
		_, err := s.db.Exec("delete from models")
		return err
	}
	where := "path not like ? || '/%' and path <> ?"
	args := []any{folders[0].Path, folders[0].Path}
	for _, f := range folders[1:] {
		where += " and path not like ? || '/%' and path <> ?"
		args = append(args, f.Path, f.Path)
	}
	args = append([]any{}, args...)
	_, err := s.db.Exec("delete from models where "+where, args...)
	return err
}

// ---- models ----

func (s *Store) UpsertModel(m Model) error {
	// the same repo scanned from two folders (or moved) keeps one id: drop
	// stale rows sharing the id at another path, then upsert by path.
	if _, err := s.db.Exec("delete from models where id = ? and path <> ?", m.ID, m.Path); err != nil {
		return err
	}
	_, err := s.db.Exec(`insert into models (id, family, quant, path, size, format, scanned, meta, provider, revision, update_available) values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
on conflict(path) do update set id = excluded.id, family = excluded.family, quant = excluded.quant, size = excluded.size, format = excluded.format, scanned = excluded.scanned, meta = excluded.meta,
provider = excluded.provider, revision = excluded.revision, update_available = excluded.update_available`,
		m.ID, m.Family, m.Quant, m.Path, m.Size, m.Format, time.Now().UnixMilli(), m.Meta, m.Provider, m.Revision, servedInt(m.UpdateAvailable))
	return err
}

// DeleteModelsUnder removes registry entries whose model path is the folder
// itself or is below it. Files on disk are not touched.
func (s *Store) DeleteModelsUnder(folder string) error {
	rows, err := s.db.Query("select path from models")
	if err != nil {
		return err
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return err
		}
		rel, err := filepath.Rel(folder, path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			paths = append(paths, path)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for _, path := range paths {
		if _, err := tx.Exec("delete from models where path = ?", path); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// ReplaceFolderModels reconciles one configured folder: stale registry rows
// below it are removed, then the models found by the latest scan are upserted.
// Provider metadata a scan cannot see in the plain <folder>/<org>/<repo>
// layout (only HF hub cache scans report it — recorded at download time
// instead) is carried over from the prior row at the same path, badge
// included, so a rescan does not wipe what a download/check recorded.
func (s *Store) ReplaceFolderModels(folder string, found []Model) error {
	prior := map[string]Model{}
	if ms, err := s.Models(); err == nil {
		for _, m := range ms {
			prior[m.Path] = m
		}
	}
	if err := s.DeleteModelsUnder(folder); err != nil {
		return err
	}
	for i := range found {
		if old, ok := prior[found[i].Path]; ok {
			scanEmpty := found[i].Provider == "" && found[i].Revision == ""
			if found[i].Provider == "" {
				found[i].Provider = old.Provider
			}
			if found[i].Revision == "" {
				found[i].Revision = old.Revision
			}
			if scanEmpty {
				found[i].UpdateAvailable = old.UpdateAvailable
			}
		}
		if err := s.UpsertModel(found[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Models() ([]Model, error) {
	rows, err := s.db.Query("select id, family, quant, path, size, format, scanned, served, meta, provider, revision, update_available, manifest from models order by id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Model
	for rows.Next() {
		var m Model
		var served, updateAvailable int
		if err := rows.Scan(&m.ID, &m.Family, &m.Quant, &m.Path, &m.Size, &m.Format, &m.Scanned, &served, &m.Meta, &m.Provider, &m.Revision, &updateAvailable, &m.Manifest); err != nil {
			return nil, err
		}
		m.Served = served != 0
		m.UpdateAvailable = updateAvailable != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetServed marks which model (by path) the Splash server has loaded.
func (s *Store) SetServed(path string, served bool) error {
	_, err := s.db.Exec("update models set served = ? where path = ?", servedInt(served), path)
	return err
}

// SetServedByID marks served by the registry's model id.
func (s *Store) SetServedByID(id string, served bool) error {
	_, err := s.db.Exec("update models set served = ? where id = ?", servedInt(served), id)
	return err
}

func servedInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ClearServed unmarks every model.
func (s *Store) ClearServed() error {
	_, err := s.db.Exec("update models set served = 0")
	return err
}

// ---- overrides ----

func (s *Store) Overrides(modelID string) (Override, error) {
	var o Override
	var raw string
	err := s.db.QueryRow("select model_id, flags from overrides where model_id = ?", modelID).Scan(&o.ModelID, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Override{ModelID: modelID, Flags: map[string]any{}}, nil
	}
	if err != nil {
		return o, err
	}
	if err := json.Unmarshal([]byte(raw), &o.Flags); err != nil {
		return Override{ModelID: modelID, Flags: map[string]any{}}, nil
	}
	return o, nil
}

// AllOverrides returns every per-model override set.
func (s *Store) AllOverrides() ([]Override, error) {
	rows, err := s.db.Query("select model_id, flags from overrides")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Override
	for rows.Next() {
		var o Override
		var raw string
		if err := rows.Scan(&o.ModelID, &raw); err != nil {
			return nil, err
		}
		o.Flags = map[string]any{}
		if err := json.Unmarshal([]byte(raw), &o.Flags); err != nil {
			o.Flags = map[string]any{}
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) SetOverride(o Override) error {
	raw, err := json.Marshal(o.Flags)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("insert into overrides (model_id, flags) values (?, ?) on conflict(model_id) do update set flags = excluded.flags", o.ModelID, string(raw))
	return err
}

// DeleteModel removes a model from the registry (its files are usually
// removed separately by the API layer before this runs).
func (s *Store) DeleteModel(id string) error {
	_, err := s.db.Exec("delete from models where id = ?", id)
	return err
}

// DeleteOverride removes a model's serve-option set.
func (s *Store) DeleteOverride(modelID string) error {
	_, err := s.db.Exec("delete from overrides where model_id = ?", modelID)
	return err
}
