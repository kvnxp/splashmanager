package splash

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"splashmanager/apiserver"
	"splashmanager/logbuf"
	"splashmanager/store"

	"github.com/egoist/mygo"
)

// SplashClient wraps Splash's HTTP surface (docs/api.md): health, status,
// models. Base URL is the app's connection setting; default is Splash's
// default port.
type SplashClient struct {
	base string
	http *http.Client
	key  string // engine --api-key bearer ("" = no auth)
}

func NewSplashClient(base string) *SplashClient {
	return &SplashClient{
		base: base,
		http: &http.Client{Timeout: 3 * time.Second},
	}
}

// SetAuthKey sets the bearer token sent on every request (llama.cpp
// --api-key; "" disables).
func (c *SplashClient) SetAuthKey(key string) { c.key = key }

func (c *SplashClient) do(ctx context.Context, path string, out any) error {
	return c.doMethod(ctx, http.MethodGet, path, nil, out)
}

// doLong runs a request with a custom timeout — generation round trips
// exceed the poll client's 3 s HTTP timeout. Carries the auth key.
func (c *SplashClient) doLong(ctx context.Context, method, path string, payload any, out any, timeout time.Duration) error {
	var rd io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	cli := *c.http
	cli.Timeout = timeout
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		msg := strings.ToValidUTF8(string(body), "?")
		if len(msg) > 400 {
			msg = msg[:400] + "…"
		}
		return fmt.Errorf("HTTP %d %s", resp.StatusCode, msg)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// streamPost runs a POST with a custom timeout and returns the raw response
// on status 200 — the caller consumes the SSE body itself (the benchmark's
// streaming chat completion). The client timeout covers the whole stream.
func (c *SplashClient) streamPost(ctx context.Context, path string, payload any, timeout time.Duration) (*http.Response, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	cli := *c.http
	cli.Timeout = timeout
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		msg := strings.ToValidUTF8(string(body), "?")
		if len(msg) > 400 {
			msg = msg[:400] + "…"
		}
		return nil, fmt.Errorf("HTTP %d %s", resp.StatusCode, msg)
	}
	return resp, nil
}

// doRaw fetches a path and returns the raw body — llama.cpp's /metrics is
// Prometheus text, not JSON.
func (c *SplashClient) doRaw(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", path, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

func (c *SplashClient) doMethod(ctx context.Context, method, path string, payload any, out any) error {
	var rd io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("splash %s: HTTP %d", path, resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

// Health returns nil when Splash answers /health.
func (c *SplashClient) Health(ctx context.Context) error {
	return c.do(ctx, "/health", nil)
}

// LoadModelByPath asks a headless engine to load the model at path —
// mlx-serve discovers nothing from a model dir (its --model-dir expects a
// parent of model dirs), so MLX and GGUF models load by path via
// POST /v1/load-model. The POST blocks until the load completes; the
// engine-side model id is the path's basename (verified against the live
// engine). The shared client's 3 s poll timeout would kill the request
// mid-load — this call runs on its own client, the context carries the
// budget.
func (c *SplashClient) LoadModelByPath(ctx context.Context, path string) error {
	b, err := json.Marshal(map[string]string{"model": path})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/load-model", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		// mlx-serve errors carry {"error":{"message": …}} — prefer the
		// message over the raw body for the UI's error modal
		detail := strings.TrimSpace(string(body))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
			detail = e.Error.Message
		}
		return fmt.Errorf("load-model: HTTP %d: %s", resp.StatusCode, detail)
	}
	return nil
}

// UnloadModelByPath frees one model in a resident-capable mlx-serve server
// without stopping the server or unloading other resident models.
func (c *SplashClient) UnloadModelByPath(ctx context.Context, path string) error {
	id := filepath.Base(path)
	b, err := json.Marshal(map[string]string{"model": id})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/unload-model", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		detail := strings.TrimSpace(string(body))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
			detail = e.Error.Message
		}
		return fmt.Errorf("unload-model: HTTP %d: %s", resp.StatusCode, detail)
	}
	return nil
}

// Status returns the typed /status snapshot.
func (c *SplashClient) Status(ctx context.Context) (*Status, error) {
	var s Status
	err := c.do(ctx, "/status", &s)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// Models returns GET /v1/models. Shapes in the wild: Splash's
// {"data":[{"id","served"}]}, and llama-server's response carrying BOTH
// {"models":[…]} (Ollama-style) and {"data":[…]} (OpenAI-style) with no
// served field at all. A data entry without an explicit "served" flag
// counts as served — only Splash ever emits the field.
func (c *SplashClient) Models(ctx context.Context) ([]ModelInfo, error) {
	var r struct {
		Data []struct {
			ID     string `json:"id"`
			Served *bool  `json:"served"`
		} `json:"data"`
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := c.do(ctx, "/v1/models", &r); err != nil {
		return nil, err
	}
	if len(r.Data) == 0 && len(r.Models) > 0 {
		out := make([]ModelInfo, 0, len(r.Models))
		for _, m := range r.Models {
			id := m.Name
			if id == "" {
				id = m.Model
			}
			if id != "" {
				out = append(out, ModelInfo{ID: id, Served: true})
			}
		}
		return out, nil
	}
	out := make([]ModelInfo, 0, len(r.Data))
	for _, m := range r.Data {
		out = append(out, ModelInfo{ID: m.ID, Served: m.Served == nil || *m.Served})
	}
	return out, nil
}

// Release asks Splash to free engine weights while idle
// (POST /v1/memory/release; 409 if busy).
func (c *SplashClient) Release(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/memory/release", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("server busy (409)")
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("release: HTTP %d", resp.StatusCode)
	}
	return nil
}

// SplashState is the snapshot pushed to the frontend every poll tick.
type SplashState struct {
	Online bool        `json:"online"`
	Model  string      `json:"model"`
	Status *Status     `json:"status,omitempty"`
	Error  string      `json:"error,omitempty"`
	Models []ModelInfo `json:"models,omitempty"`
}

// Service is bound to the frontend: it keeps the latest poll snapshot and
// exposes typed calls (src/mygo.ts).
type Service struct {
	client *SplashClient
	st     *store.Store
	pm     *ProcessManager
	relay  *apiserver.Server
	logs   *logbuf.Buffer

	mu     sync.RWMutex
	online bool
	model  string
	status *Status
	models []ModelInfo
	errStr string

	engMu       sync.Mutex
	engBusy     map[EngineKind]bool
	engMsg      map[EngineKind]string
	engProgress map[EngineKind]int
	engCancel   map[EngineKind]bool

	autoMu sync.Mutex
	autoID string // model id whose on-demand load is in flight, "" when idle

	// routerSync rewrites the standalone router's state file immediately
	// (set by main via SetRouterSync; the 2 s poll loop covers the rest).
	routerSync func()

	// appExit quits the app (set by main via SetExit; API.ExitApp runs it
	// after the optional unload — the tray and the web UI route through it).
	appExit func()

	dlm *DownloadManager
	// authKey is the engine --api-key (llama.cpp); the client re-applies
	// it on every base change
	authKey string
}

func NewService(base string) *Service {
	return &Service{
		client:      NewSplashClient(base),
		engBusy:     map[EngineKind]bool{},
		engMsg:      map[EngineKind]string{},
		engProgress: map[EngineKind]int{},
		engCancel:   map[EngineKind]bool{},
	}
}

// API returns the JSON-safe surface bound to the frontend.
func (s *Service) API() API { return API{svc: s} }

// SetLogs attaches the shared log buffer.
func (s *Service) SetLogs(b *logbuf.Buffer) { s.logs = b }

// pushLog appends an app-side line to the shared buffer (no-op without one).
func (s *Service) pushLog(source, text string) {
	if s.logs != nil {
		s.logs.Push(source, text)
	}
}

// SetStore attaches the SQLite store and (optionally) starts scans on it.
func (s *Service) SetStore(st *store.Store) {
	s.mu.Lock()
	s.st = st
	s.pm = NewProcessManager(s, st)
	s.pm.SetLogSink(func(text string) { s.pushLog("engine", text) })
	s.mu.Unlock()
	// Reconnect to a healthy engine that outlived the previous app session.
	// Do not kill it: the app's explicit quit and window close leave it in
	// the background for the next session.
	s.pm.RecoverRunningEngine()
	// llama.cpp --api-key: the poller must authenticate like any client
	if key, _ := st.LlamaOptions()["llama_api_key"]; key != "" {
		s.authKey = key
		s.client.SetAuthKey(key)
	}
	// download manager: persisted queue + worker loop
	if s.dlm == nil {
		s.dlm = NewDownloadManager(s)
	}
	s.dlm.Start()
	// provider HTTP calls log into the downloads filter (the way to see
	// exactly which request failed and with what URL)
	logs := s.logs
	providerLog = func(format string, a ...any) {
		if logs != nil {
			logs.Push("downloads", fmt.Sprintf(format, a...))
		}
	}
}

// tokenFor returns the stored provider token for a download provider
// ("" when unset or the provider is unknown).
func (s *Service) tokenFor(provider string) string {
	s.mu.RLock()
	st := s.st
	s.mu.RUnlock()
	if st == nil {
		return ""
	}
	key := "hf_token"
	if provider == "modelscope" {
		key = "modelscope_token"
	}
	tok, _ := st.GetSetting(key)
	return tok
}

// SetRelay attaches the embedded API relay and starts it.
func (s *Service) SetRelay(r *apiserver.Server) error {
	s.mu.Lock()
	s.relay = r
	s.mu.Unlock()
	return r.Start(r.Config())
}

// RelayBase returns the Splash base URL the relay proxies to.
func (s *Service) RelayBase() string { return s.client.base }

// SetRouterSync registers the hook that rewrites the standalone router's
// state file right after an API setting changes.
func (s *Service) SetRouterSync(fn func()) {
	s.mu.Lock()
	s.routerSync = fn
	s.mu.Unlock()
}

// syncRouter runs the router-sync hook if one is registered.
func (s *Service) syncRouter() {
	s.mu.RLock()
	fn := s.routerSync
	s.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// SetExit registers the hook that quits the app (main installs it so the
// tray menu and the web UI's Exit button run the real quit sequence).
func (s *Service) SetExit(fn func()) {
	s.mu.Lock()
	s.appExit = fn
	s.mu.Unlock()
}

// runExit runs the app-exit hook if one is registered.
func (s *Service) runExit() {
	s.mu.RLock()
	fn := s.appExit
	s.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// SetBase points the client at another Splash server URL (no persist).
func (s *Service) SetBase(base string) {
	s.mu.Lock()
	s.client = NewSplashClient(base)
	if s.authKey != "" {
		s.client.SetAuthKey(s.authKey)
	}
	s.mu.Unlock()
}

func (s *Service) snapshot() SplashState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	model := s.model
	models := s.models
	if model == "" && models != nil {
		for _, m := range models {
			if m.Served {
				model = m.ID
			}
		}
	}
	return SplashState{Online: s.online, Model: model, Status: s.status, Error: s.errStr, Models: models}
}

// API is the JSON-safe surface bound to the frontend. The poll loop lives on
// Service and is not bound.
type API struct{ svc *Service }

// GetState returns the latest polled snapshot (no network call).
func (a API) GetState() SplashState { return a.svc.snapshot() }

// SetBase points the client at another Splash server URL.
func (a API) SetBase(base string) {
	a.svc.mu.Lock()
	a.svc.client = NewSplashClient(base)
	if a.svc.authKey != "" {
		a.svc.client.SetAuthKey(a.svc.authKey)
	}
	a.svc.mu.Unlock()
}

// Folders returns the configured model folders.
func (a API) Folders() []store.Folder {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return []store.Folder{}
	}
	fs, err := st.Folders()
	if err != nil {
		log.Println("folders:", err)
		return []store.Folder{}
	}
	if fs == nil {
		return []store.Folder{}
	}
	return fs
}

// AddFolder registers a model folder and scans it immediately, returning
// how many models were found ("" = none).
func (a API) AddFolder(path string) (string, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return "", fmt.Errorf("store not ready")
	}
	if err := st.AddFolder(path); err != nil {
		return "", err
	}
	ms, err := store.ScanFolder(path)
	if err != nil {
		return "", err
	}
	for _, m := range ms {
		if err := st.UpsertModel(m); err != nil {
			return "", err
		}
	}
	switch len(ms) {
	case 0:
		return "No models found in " + path, nil
	case 1:
		return "Found 1 model: " + ms[0].ID, nil
	default:
		return fmt.Sprintf("Found %d models", len(ms)), nil
	}
}

// RemoveFolder deletes a folder from the config (models on disk untouched).
func (a API) RemoveFolder(id int64) error {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	return st.RemoveFolder(id)
}

// SetDefaultFolder marks one folder default.
func (a API) SetDefaultFolder(id int64) error {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	return st.SetDefaultFolder(id)
}

// ScanAll rescans every configured folder into the model registry.
func (a API) ScanAll() (int, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return 0, fmt.Errorf("store not ready")
	}
	n := 0
	fs, err := st.Folders()
	if err != nil {
		return 0, err
	}
	for _, f := range fs {
		if err := a.svc.rescanFolder(st, f.Path); err != nil {
			log.Println("scan", f.Path, ":", err)
			if fi, statErr := os.Stat(f.Path); statErr != nil || fi == nil || !fi.IsDir() {
				if purgeErr := st.DeleteModelsUnder(f.Path); purgeErr != nil {
					log.Println("purge missing folder", f.Path, ":", purgeErr)
				}
			}
			continue
		}
		n++
	}
	if err := st.PruneOutside(fs); err != nil {
		log.Println("prune:", err)
	}
	return n, nil
}

// KnownModels returns the model registry (SQLite) with served state.
func (a API) KnownModels() []store.Model {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return []store.Model{}
	}
	ms, err := st.Models()
	if err != nil {
		log.Println("models:", err)
		return []store.Model{}
	}
	if ms == nil {
		return []store.Model{}
	}
	return ms
}

// DeleteModel removes a model: its files on disk (only a model directory
// strictly inside a configured folder) plus the registry row and any serve
// options for it. Refuses a model the managed engine is serving, a folder
// itself, or a path outside every configured folder.
func (a API) DeleteModel(id string) error {
	a.svc.mu.RLock()
	st := a.svc.st
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	if pm != nil && pm.IsServing(id) {
		return fmt.Errorf("model %s is being served — unload it before deleting", id)
	}
	var m store.Model
	ms, err := st.Models()
	if err != nil {
		return err
	}
	for _, x := range ms {
		if x.ID == id {
			m = x
			break
		}
	}
	if m.ID == "" {
		return fmt.Errorf("unknown model: %s", id)
	}
	abs, err := filepath.Abs(m.Path)
	if err != nil {
		return err
	}
	folders, err := st.Folders()
	if err != nil {
		return err
	}
	inside := false
	for _, f := range folders {
		fabs, ferr := filepath.Abs(f.Path)
		if ferr != nil {
			continue
		}
		if abs == fabs {
			continue // the folder itself: never delete
		}
		rel, rerr := filepath.Rel(fabs, abs)
		if rerr != nil {
			continue
		}
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		inside = true
		break
	}
	if !inside {
		return fmt.Errorf("refusing to delete %s: not inside a configured model folder", m.Path)
	}
	if err := os.RemoveAll(abs); err != nil {
		return err
	}
	if err := st.DeleteModel(id); err != nil {
		return err
	}
	if err := st.DeleteOverride(id); err != nil {
		return err
	}
	if pm != nil {
		pm.ForgetModel(id) // drop any stale failed-load state for the gone model
	}
	return nil
}

// RecentLogs returns the last n lines of the app log buffer.
func (a API) RecentLogs(n int) []logbuf.Line {
	a.svc.mu.RLock()
	b := a.svc.logs
	a.svc.mu.RUnlock()
	if b == nil {
		return []logbuf.Line{}
	}
	return b.Recent(n)
}

// SplashBase returns the current Splash server URL.
func (a API) SplashBase() string {
	a.svc.mu.RLock()
	defer a.svc.mu.RUnlock()
	return a.svc.client.base
}

// SetSplashBase points the client (poller and relay upstream) at a new
// Splash server URL and persists it.
func (a API) SetSplashBase(base string) error {
	a.svc.mu.Lock()
	a.svc.client = NewSplashClient(base)
	if a.svc.authKey != "" {
		a.svc.client.SetAuthKey(a.svc.authKey)
	}
	st := a.svc.st
	a.svc.mu.Unlock()
	if st != nil {
		return st.SetSetting("splash_base", base)
	}
	return nil
}

// PingSplash probes a URL's /health without changing the client.
func (a API) PingSplash(base string) error {
	if base == "" {
		return fmt.Errorf("empty URL")
	}
	return NewSplashClient(base).Health(context.Background())
}

// Iface is one network interface's address.
type Iface struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
}

// Iface is also the shape stored in the api_interfaces setting.
// AddedInterfaces returns the interfaces the user added (relay listens on
// them besides 127.0.0.1).
func (a API) AddedInterfaces() []Iface {
	a.svc.mu.RLock()
	srv, st := a.svc.relay, a.svc.st
	a.svc.mu.RUnlock()
	if srv == nil || st == nil {
		return []Iface{}
	}
	raw, _ := st.GetSetting("api_interfaces")
	out := []Iface{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		out = []Iface{}
	}
	return out
}

// AddInterface adds an interface IP (by its name from ListInterfaces) to the
// relay's listen list and restarts the listeners.
func (a API) AddInterface(ip, name string) error {
	a.svc.mu.RLock()
	srv, st := a.svc.relay, a.svc.st
	a.svc.mu.RUnlock()
	if srv == nil || st == nil {
		return fmt.Errorf("api server not ready")
	}
	added := a.AddedInterfaces()
	for _, f := range added {
		if f.IP == ip {
			return nil
		}
	}
	added = append(added, Iface{Name: name, IP: ip})
	raw, _ := json.Marshal(added)
	if err := st.SetSetting("api_interfaces", string(raw)); err != nil {
		return err
	}
	if err := srv.Start(srv.Config()); err != nil {
		return err
	}
	a.svc.syncRouter()
	return nil
}

// RemoveInterface drops an added interface and restarts the listeners.
func (a API) RemoveInterface(ip string) error {
	a.svc.mu.RLock()
	srv, st := a.svc.relay, a.svc.st
	a.svc.mu.RUnlock()
	if srv == nil || st == nil {
		return fmt.Errorf("api server not ready")
	}
	added := a.AddedInterfaces()
	kept := added[:0]
	for _, f := range added {
		if f.IP != ip {
			kept = append(kept, f)
		}
	}
	raw, _ := json.Marshal(kept)
	if err := st.SetSetting("api_interfaces", string(raw)); err != nil {
		return err
	}
	if err := srv.Start(srv.Config()); err != nil {
		return err
	}
	a.svc.syncRouter()
	return nil
}

// ListInterfaces returns the machine's interfaces with their IPs (for the
// Network settings: pick where the relay listens).
func (a API) ListInterfaces() []Iface {
	out := []Iface{}
	ifaces, err := net.Interfaces()
	if err != nil {
		log.Println("interfaces:", err)
		return out
	}
	for _, ifc := range ifaces {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ip := addr.(*net.IPNet); ip != nil && ip.IP.To4() != nil && !ip.IP.IsLoopback() {
				out = append(out, Iface{Name: ifc.Name, IP: ip.IP.String()})
			}
		}
	}
	return out
}

// GetAPIBind returns the relay's current bind reference (kept for compat;
// the listen list is AddedInterfaces plus 127.0.0.1).
func (a API) GetAPIBind() string {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return "127.0.0.1"
	}
	v, _ := st.GetSetting("api_bind")
	if v == "" {
		return "127.0.0.1"
	}
	return v
}

// SetAPIBind kept for compat: binds only 127.0.0.1 (clears extras when bind
// is loopback, no-op otherwise).
func (a API) SetAPIBind(bind string) error {
	a.svc.mu.RLock()
	srv, st := a.svc.relay, a.svc.st
	a.svc.mu.RUnlock()
	if st == nil || srv == nil {
		return fmt.Errorf("api server not ready")
	}
	if err := st.SetSetting("api_bind", bind); err != nil {
		return err
	}
	return srv.Start(srv.Config())
}

// LoadModel starts (or restarts) the Splash server process with a model.
func (a API) LoadModel(modelID string) (string, error) {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return "", fmt.Errorf("process manager not ready")
	}
	if err := pm.LoadModel(modelID); err != nil {
		a.svc.pushLog("app", "load "+modelID+" failed: "+err.Error())
		return "", err
	}
	return pm.Status(), nil
}

// MissingLoadPaths lists the model's configured files that are not on disk.
// A load leaves them out (draft, mmproj), so the UI asks before loading.
func (a API) MissingLoadPaths(modelID string) []string {
	st, err := a.store()
	if err != nil {
		return nil
	}
	ovr, err := st.Overrides(modelID)
	if err != nil {
		return nil
	}
	// initialized: a nil slice marshals to JSON null over the web RPC,
	// and the UI reads .length on the result (desktop bridge hides it)
	missing := []string{}
	for _, key := range []string{"draft_path", "llama_mmproj"} {
		p, _ := ovr.Flags[key].(string)
		if p != "" && !pathExists(p) {
			missing = append(missing, p)
		}
	}
	return missing
}

// LoadModelWith loads a model with the chosen engine kind (and llama.cpp
// runner) for this load only; the model's saved override is not changed.
func (a API) LoadModelWith(modelID, kind, runner string) (string, error) {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return "", fmt.Errorf("process manager not ready")
	}
	if err := pm.LoadModelWith(modelID, LoadChoice{Kind: EngineKindFrom(kind), Runner: runner}); err != nil {
		a.svc.pushLog("app", "load "+modelID+" with "+kind+" failed: "+err.Error())
		return "", err
	}
	return pm.Status(), nil
}

// UnloadModel stops the Splash server process (soft release first).
func (a API) UnloadModel() (string, error) {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return "", fmt.Errorf("process manager not ready")
	}
	if err := pm.UnloadModel(); err != nil {
		return "", err
	}
	return pm.Status(), nil
}

// ExitApp quits the app. complete=false is "exit front": the app closes and
// the engine keeps serving in the background. complete=true is "exit
// complete": the model unloads first, then the app quits.
func (a API) ExitApp(complete bool) (string, error) {
	if complete {
		if _, err := a.UnloadModel(); err != nil {
			return "", err
		}
	}
	a.svc.runExit()
	return "ok", nil
}

// RequestRecord is one captured request from the router's ring buffer —
// every method and path that reached the router (the Logs view shows them
// while the toggle is on).
type RequestRecord struct {
	Seq      int64  `json:"seq"`
	At       int64  `json:"at"` // unix milliseconds when the request arrived
	Method   string `json:"method"`
	Path     string `json:"path"`
	Model    string `json:"model"`
	Status   int    `json:"status"`
	DurMS    int64  `json:"dur_ms"`
	ReqBytes int64  `json:"req_bytes"`
	ResBytes int64  `json:"res_bytes"`
	Effort   string `json:"effort,omitempty"`   // reasoning effort the engine received; "" = not reasoning (Status 0 = in flight)
	ReqBody  string `json:"req_body,omitempty"` // truncated, opt-in
	ResBody  string `json:"res_body,omitempty"` // truncated, opt-in

	ReqHeaders string `json:"req_headers,omitempty"` // "Key: value" dump, opt-in
	ResHeaders string `json:"res_headers,omitempty"` // "Key: value" dump, opt-in
}

// AutoLoadResult is the load-on-demand answer: Served = proxy now,
// Retry = the model is loading and the caller should keep waiting,
// Reason = why it cannot be served yet.
type AutoLoadResult struct {
	Served bool   `json:"served"`
	Retry  bool   `json:"retry"`
	Reason string `json:"reason"`
}

// AutoLoad wraps the relay's load-on-demand hook for external callers: the
// standalone router asks through the RPC bridge so a generation request for
// a registered but unloaded model triggers the load instead of failing with
// the engine's 404. Same semantics as Service.AutoLoad.
func (a API) AutoLoad(modelID string) AutoLoadResult {
	reason, retry := a.svc.AutoLoad(modelID)
	return AutoLoadResult{Served: reason == "", Retry: retry, Reason: reason}
}

func boolSetting(on bool) string {
	if on {
		return "1"
	}
	return ""
}

// LogRequests reports whether the Logs view shows the captured requests
// (setting log_requests).
func (a API) LogRequests() bool {
	st, err := a.store()
	if err != nil {
		return false
	}
	v, _ := st.GetSetting("log_requests")
	return v == "1"
}

// SetLogRequests persists the toggle — app-side display only, the router
// keeps capturing regardless.
func (a API) SetLogRequests(on bool) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetSetting("log_requests", boolSetting(on))
}

// LogRequestBodies reports whether the router captures request/response
// bodies in the ring (setting log_request_bodies).
func (a API) LogRequestBodies() bool {
	st, err := a.store()
	if err != nil {
		return false
	}
	v, _ := st.GetSetting("log_request_bodies")
	return v == "1"
}

// SetLogRequestBodies persists the toggle and syncs the router so it starts
// (or stops) capturing bodies within a second, no restart needed.
func (a API) SetLogRequestBodies(on bool) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	if err := st.SetSetting("log_request_bodies", boolSetting(on)); err != nil {
		return err
	}
	a.svc.syncRouter()
	return nil
}

// LogFilterRules are the Logs view's request filter rules: when Include is
// non-empty only paths matching one of its patterns show; Exclude patterns
// always win (a path matching both is hidden). Patterns support * as a
// wildcard ("/assets/*", "/v1/*"); anything else is an exact path match.
type LogFilterRules struct {
	Include []string `json:"include"`
	Exclude []string `json:"exclude"`
}

// LogFilters returns the persisted request filter rules (setting
// log_filters). Unset rules default to excluding /rpc: the app's own UI
// bridge traffic is the ring's biggest noise source and is hidden until
// the user enables it in the Logs view.
func (a API) LogFilters() LogFilterRules {
	out := LogFilterRules{}
	st, err := a.store()
	if err != nil {
		return out
	}
	v, _ := st.GetSetting("log_filters")
	if v == "" {
		return LogFilterRules{Include: []string{}, Exclude: []string{"/rpc"}}
	}
	_ = json.Unmarshal([]byte(v), &out)
	if out.Include == nil {
		out.Include = []string{}
	}
	if out.Exclude == nil {
		out.Exclude = []string{}
	}
	return out
}

// SetLogFilters persists the request filter rules.
func (a API) SetLogFilters(rules LogFilterRules) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	if rules.Include == nil {
		rules.Include = []string{}
	}
	if rules.Exclude == nil {
		rules.Exclude = []string{}
	}
	raw, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	return st.SetSetting("log_filters", string(raw))
}

// routerRequest calls one /logs/* endpoint on the router with the API key.
func (a API) routerRequest(method, path string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", apiPort(st))
	req, err := http.NewRequest(method, base+path, nil)
	if err != nil {
		return err
	}
	if key, _ := st.GetSetting("api_key"); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("router returned %d", resp.StatusCode)
	}
	return nil
}

// APIRequests polls the router's request ring (oldest first). An
// unreachable router is an error — the Logs view keeps what it has.
func (a API) APIRequests() ([]RequestRecord, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", apiPort(st))
	req, err := http.NewRequest(http.MethodGet, base+"/logs/requests", nil)
	if err != nil {
		return nil, err
	}
	if key, _ := st.GetSetting("api_key"); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("router returned %d", resp.StatusCode)
	}
	out := []RequestRecord{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []RequestRecord{}
	}
	return out, nil
}

// APIRequest fetches one full ring record (bodies and headers included)
// by seq — the detail the Logs modal shows on click. The polled list
// (APIRequests) is metadata-only; this is the on-demand big payload.
func (a API) APIRequest(seq int64) (RequestRecord, error) {
	st, err := a.store()
	if err != nil {
		return RequestRecord{}, err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", apiPort(st))
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/logs/request?seq=%d", base, seq), nil)
	if err != nil {
		return RequestRecord{}, err
	}
	if key, _ := st.GetSetting("api_key"); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return RequestRecord{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return RequestRecord{}, fmt.Errorf("router returned %d", resp.StatusCode)
	}
	var out RequestRecord
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return RequestRecord{}, err
	}
	return out, nil
}

// ClearLogs empties the app log buffer (the text lines the Logs view
// shows under all/app/engine/downloads). Without it a UI-side clear is
// cosmetic: the next RecentLogs resurrects every line.
func (a API) ClearLogs() error {
	a.svc.mu.RLock()
	b := a.svc.logs
	a.svc.mu.RUnlock()
	if b != nil {
		b.Clear()
	}
	return nil
}

// ClearAPIRequests empties the router's request ring.
func (a API) ClearAPIRequests() error {
	return a.routerRequest(http.MethodPost, "/logs/requests/clear")
}

// UnloadResidentModel frees one mlx-serve resident model. With limit 1 it
// performs the normal full process unload.
func (a API) UnloadResidentModel(modelID string) (string, error) {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return "", fmt.Errorf("process manager not ready")
	}
	if err := pm.UnloadResident(modelID); err != nil {
		return "", err
	}
	return pm.Status(), nil
}

// ResidentModels returns the model IDs currently resident in the process
// manager. For one-process engines this is at most the serving model.
func (a API) ResidentModels() []string {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return []string{}
	}
	res := pm.ResidentModels()
	if res == nil {
		return []string{}
	}
	return res
}

// ProcessServing returns the model id the process manager is (re)starting,
// "" when none. The UI drives load progress from it: the engine is offline
// until the load finishes, so its own served state is empty meanwhile.
func (a API) ProcessServing() string {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return ""
	}
	return pm.Serving()
}

// ProcessStatus returns stopped | starting | ready | failed.
func (a API) ProcessStatus() string {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return "stopped"
	}
	return pm.Status()
}

// LoadProgress returns the stage of the current load, parsed from the
// engine's log lines (starting | loading | warming + step/steps | ready).
func (a API) LoadProgress() LoadProgress {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return LoadProgress{Stage: "stopped"}
	}
	return pm.LoadProgress()
}

// MemoryMeta is the architecture geometry + memory snapshot the modal's RAM
// estimator computes from: KV bytes/token = 2 (K+V) × kv_heads × key_len ×
// bytes-per-elem (the selected quantization), scaled by layers and sequences.
// UsableBytes is the GPU wired limit — read straight from the system
// (iogpu.wired_limit_mb when set, else the derived 7/8 default).
type MemoryMeta struct {
	WeightsBytes int64  `json:"weights_bytes"`
	DraftBytes   int64  `json:"draft_bytes"`
	DraftKind    string `json:"draft_kind"`
	MmprojBytes  int64  `json:"mmproj_bytes"`
	PLEBytes     int64  `json:"ple_bytes"`
	KVOffload    bool   `json:"kv_offload"`
	GPULayers    string `json:"gpu_layers"`
	Parallel     int64  `json:"parallel"`
	Layers       int64  `json:"layers"`
	Heads        int64  `json:"heads"`
	KVHeads      int64  `json:"kv_heads"`
	KeyLen       int64  `json:"key_len"`
	ValueLen     int64  `json:"value_len"`
	NativeCtx    int64  `json:"native_ctx"`
	RAMBytes     int64  `json:"ram_bytes"`
	UsableBytes  int64  `json:"usable_bytes"`
}

// draftMemoryBytes returns the resident disk size of an explicit local draft.
// Empty/family-default drafts and missing paths add zero; unsupported DSpark
// drafts add zero for every engine except llama.cpp.
func draftMemoryBytes(engine EngineKind, draftPath string) int64 {
	draftPath = strings.TrimSpace(draftPath)
	if draftPath == "" {
		return 0
	}
	kind := draftKind(draftPath)
	if kind == "dspark" && engine != EngineLlamaCpp {
		return 0
	}
	fi, err := os.Stat(draftPath)
	if err != nil {
		return 0
	}
	if engine == EngineLlamaCpp {
		resolved, err := resolveLlamaDraft(draftPath)
		if err != nil {
			return 0
		}
		if fi, err := os.Stat(resolved); err == nil && !fi.IsDir() {
			return fi.Size()
		}
		return 0
	}
	if !fi.IsDir() {
		return fi.Size()
	}
	var size int64
	_ = filepath.WalkDir(draftPath, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry == nil || entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err == nil {
			size += info.Size()
		}
		return nil
	})
	return size
}

// ggufResidentBytes sums every shard that belongs to a split GGUF model.
// Standalone .gguf files return their own size. Missing/unreadable dirs fail
// closed instead of returning a misleading partial estimate.
func ggufResidentBytes(dir string) (int64, bool) {
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return 0, false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, false
	}
	var standalone []string
	var shards []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".gguf") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		path := filepath.Join(dir, entry.Name())
		if store.SplitShardMatch(name) != "" {
			shards = append(shards, path)
		} else {
			standalone = append(standalone, path)
		}
	}
	files := standalone
	if len(files) == 0 {
		files = shards
	}
	if len(files) == 0 {
		return 0, false
	}
	sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
	var size int64
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil {
			return 0, false
		}
		size += info.Size()
	}
	return size, true
}

// ModelMemoryMeta returns one model's architecture geometry (from the scan:
// the GGUF header or the MLX config.json) plus the Mac's physical RAM —
// the frontend turns that into the model+context estimate.
func (a API) ModelMemoryMeta(modelID, engine, draftPath string) (MemoryMeta, error) {
	var out MemoryMeta
	st, err := a.store()
	if err != nil {
		return out, err
	}
	out.DraftKind = draftKind(draftPath)
	out.DraftBytes = draftMemoryBytes(EngineKindFrom(engine), draftPath)
	if EngineKindFrom(engine) == EngineLlamaCpp {
		ovr, _ := st.Overrides(modelID)
		gl, _ := st.GetLaunchOptions()
		parallel := stringDefault(ovr.Flags["llama_parallel"], gl["llama_parallel"])
		isQwen4 := strings.Contains(strings.ToLower(modelID+" "+draftPath), "qwen4")
		if isQwen4 && parallel == "" {
			parallel = "4"
		}
		if n, err := strconv.ParseInt(parallel, 10, 64); err == nil && n > 0 {
			out.Parallel = n
		} else if out.Parallel == 0 {
			out.Parallel = 1
		}
		out.KVOffload = stringDefault(ovr.Flags["llama_kv_offload"], gl["llama_kv_offload"]) != "off"
		out.GPULayers, _ = ovr.Flags["llama_gpu_layers"].(string)
		if mmproj, _ := ovr.Flags["llama_mmproj"].(string); mmproj != "" {
			if fi, err := os.Stat(mmproj); err == nil && !fi.IsDir() {
				out.MmprojBytes = fi.Size()
			}
		}
		if ple, _ := ovr.Flags["llama_ple"].(string); ple != "" {
			if fi, err := os.Stat(ple); err == nil && !fi.IsDir() {
				out.PLEBytes = fi.Size()
			}
		}
	}
	ms, err := st.Models()
	if err != nil {
		return out, err
	}
	for _, m := range ms {
		if m.ID == modelID {
			// multi-quant GGUF repos: m.Size is the whole directory (every
			// quant variant) — the estimate must use the file that actually
			// loads (the same one the launch resolves)
			out.WeightsBytes = m.Size
			if m.Format == "gguf" {
				if size, ok := ggufResidentBytes(m.Path); ok {
					out.WeightsBytes = size
				}
			}
			if m.Meta != "" {
				if err := json.Unmarshal([]byte(m.Meta), &out); err != nil {
					// stale or malformed cached metadata must not hide live config
					// geometry from the model directory
					out = MemoryMeta{WeightsBytes: out.WeightsBytes, DraftBytes: out.DraftBytes, DraftKind: out.DraftKind}
				}
			}
			if out.Layers == 0 || out.KVHeads == 0 || out.KeyLen == 0 {
				metaJSON := ""
				if m.Format == "mlx" {
					metaJSON = store.MLXMemoryMeta(m.Path)
				} else if m.Format == "gguf" {
					metaJSON = store.GgufMemoryMeta(m.Path)
				}
				if metaJSON != "" {
					if err := json.Unmarshal([]byte(metaJSON), &out); err != nil {
						return out, err
					}
				}
			}
			break
		}
	}
	// physical RAM: hw.memsize (the app targets macOS; a read failure just
	// leaves RAMBytes 0 and the estimate shows without the RAM comparison)
	out.RAMBytes, _ = physicalRAM()
	// the wired limit straight from the system: iogpu.wired_limit_mb when
	// the user set it (> 0); 0 means auto — the engines then derive 7/8 of
	// physical RAM (matches [wired] limit=28672 MB on a 32 GB Mac)
	if mb, err := iogpuWiredLimitMB(); err == nil && mb > 0 {
		out.UsableBytes = int64(mb) * 1024 * 1024
	} else if out.RAMBytes > 0 {
		out.UsableBytes = out.RAMBytes * 7 / 8
	}
	return out, nil
}

// iogpuWiredLimitMB reads the GPU wired-limit sysctl (Apple Silicon; 0 =
// auto — macOS picks the default, no override in place).
var iogpuWiredLimitMB = sync.OnceValues(func() (uint64, error) {
	out, err := exec.Command("sysctl", "-n", "iogpu.wired_limit_mb").Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
})

// physicalRAM returns the Mac's physical RAM in bytes (0 on failure) —
// cached: hw.memsize does not change within a boot.
var physicalRAM = sync.OnceValues(func() (int64, error) {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
})

// ProcessEngineKind is the engine kind of the running attempt ("" when
// nothing runs) — the dashboard keys its metrics view off it.
// MlxOptions returns the mlx-serve engine-level options map (Settings →
// Engine → MLX-serve; {} when unset).
func (a API) MlxOptions() (map[string]string, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	return st.MLXOptions(), nil
}

// ModelCaps are the cheap capability signals the model modal badges.
type ModelCaps struct {
	Vision bool   `json:"vision"`
	Mmproj string `json:"mmproj"` // GGUF vision projector path ("" = none)
}

// modelCapsFor is the vision detector: GGUF models carry vision via an
// mmproj*.gguf next to the weights (llama.cpp loads it from the model dir
// automatically); MLX models declare a vision encoder in their config.json
// ("vision_config").
func modelCapsFor(m store.Model) ModelCaps {
	var caps ModelCaps
	dir := m.Path
	if fi, err := os.Stat(dir); err != nil {
		return caps
	} else if !fi.IsDir() {
		dir = filepath.Dir(dir)
	}
	if m.Format == "gguf" {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return caps
		}
		for _, e := range entries {
			name := strings.ToLower(e.Name())
			if strings.Contains(name, "mmproj") && strings.HasSuffix(name, ".gguf") {
				caps.Vision = true
				caps.Mmproj = filepath.Join(dir, e.Name())
				break
			}
		}
		return caps
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return caps
	}
	var cfg map[string]any
	if json.Unmarshal(b, &cfg) == nil {
		if _, ok := cfg["vision_config"]; ok {
			caps.Vision = true
		}
	}
	return caps
}

// ModelCapabilities detects one model's capabilities.
func (a API) ModelCapabilities(id string) (ModelCaps, error) {
	var caps ModelCaps
	st, err := a.store()
	if err != nil {
		return caps, err
	}
	ms, err := st.Models()
	if err != nil {
		return caps, err
	}
	for _, m := range ms {
		if m.ID == id {
			return modelCapsFor(m), nil
		}
	}
	return caps, fmt.Errorf("no such model: %s", id)
}

// ModelCapsEntry is one model's badge data: vision support and the
// configured draft path (the modal's Draft card override).
type ModelCapsEntry struct {
	Vision bool   `json:"vision"`
	Mmproj string `json:"mmproj"`
	Draft  string `json:"draft"`
}

// ModelCapsBatch returns the badge data for every registry model in one
// call — the model list renders an icon per row.
func (a API) ModelCapsBatch() (map[string]ModelCapsEntry, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	ms, err := st.Models()
	if err != nil {
		return nil, err
	}
	out := map[string]ModelCapsEntry{}
	for _, m := range ms {
		caps := modelCapsFor(m)
		entry := ModelCapsEntry{Vision: caps.Vision, Mmproj: caps.Mmproj}
		if ovr, err := st.Overrides(m.ID); err == nil {
			if d, ok := ovr.Flags["draft_path"].(string); ok {
				entry.Draft = d
			}
		}
		out[m.ID] = entry
	}
	return out, nil
}

// CacheStats describes app-managed disk cache usage.
type CacheStats struct {
	Files       int64    `json:"files"`
	Bytes       int64    `json:"bytes"`
	FreeBytes   int64    `json:"free_bytes"`
	Directories []string `json:"directories"`
}

func cacheRoots(st *store.Store) []string {
	roots := []string{}
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		for _, cur := range roots {
			if cur == p {
				return
			}
		}
		roots = append(roots, p)
	}
	if opts, err := st.GetLaunchOptions(); err == nil {
		if opts["persistent_cache"] != "off" {
			cacheDir := strings.TrimSpace(opts["cache_dir"])
			if cacheDir == "" {
				cacheDir = filepath.Join(store.DataDir(), "cache")
			}
			add(cacheDir)
		}
	} else {
		add(filepath.Join(store.DataDir(), "cache"))
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		add(filepath.Join(home, ".mlx-serve", "kv-cache"))
	}
	return roots
}

func cacheDirStats(root string) (int64, int64) {
	var files, bytes int64
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if info, err := entry.Info(); err == nil {
			files++
			bytes += info.Size()
		}
		return nil
	})
	return files, bytes
}

// CacheStats returns app-managed cache file count, total size and free disk.
func (a API) CacheStats() CacheStats {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	out := CacheStats{}
	if st == nil {
		return out
	}
	roots := cacheRoots(st)
	out.Directories = roots
	for _, root := range roots {
		files, bytes := cacheDirStats(root)
		out.Files += files
		out.Bytes += bytes
	}
	for _, root := range roots {
		if free, err := (API{svc: a.svc}).DiskFree(root); err == nil {
			out.FreeBytes = free
			break
		}
	}
	if out.FreeBytes == 0 {
		if free, err := (API{svc: a.svc}).DiskFree(store.DataDir()); err == nil {
			out.FreeBytes = free
		}
	}
	return out
}

// ClearCache removes app-managed cache files only. It works while the
// engine is loaded: cache files are unlinked and the engine recreates the
// ones it needs.
func (a API) ClearCache() error {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	for _, root := range cacheRoots(st) {
		if err := os.RemoveAll(root); err != nil {
			return err
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// DiskFree returns the free bytes on the volume holding path.
func (a API) DiskFree(path string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}

// ModelOnDisk walks <folder>/<org>/<repo> and sums the complete files
// already present (the already-downloaded badge in the download dialog;
// .part files do not count).
// OnDiskInfo is what's already downloaded: bytes + complete file count.
type OnDiskInfo struct {
	Bytes int64 `json:"bytes"`
	Files int   `json:"files"`
}

// ModelOnDisk walks <folder>/<org>/<repo> and sums the complete files
// already present (the already-downloaded badge in the download dialog;
// .part files do not count).
func (a API) ModelOnDisk(provider, repo, destFolder string) (OnDiskInfo, error) {
	org, name := repo, repo
	if i := strings.IndexByte(repo, '/'); i >= 0 {
		org, name = repo[:i], repo[i+1:]
	}
	dir := filepath.Join(destFolder, org, name)
	var info OnDiskInfo
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // missing dir = nothing on disk
		}
		if d.IsDir() || strings.HasSuffix(p, ".part") {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			info.Bytes += fi.Size()
			info.Files++
		}
		return nil
	})
	return info, nil
}

// OpenURL opens a URL in the system browser (gated-model links).
func (a API) OpenURL(url string) error {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return fmt.Errorf("not an http(s) URL")
	}
	return exec.Command("open", url).Start()
}

// RevealPath shows a file in Finder (macOS open -R).
func (a API) RevealPath(path string) error {
	if path == "" {
		return fmt.Errorf("empty path")
	}
	return exec.Command("open", "-R", path).Start()
}

// LlamaOptions returns the llama.cpp engine-level options map (Settings →
// Engine → llama.cpp; {} when unset).
func (a API) LlamaOptions() (map[string]string, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	return st.LlamaOptions(), nil
}

// SetLlamaOptions persists the llama.cpp engine-level options map and
// keeps the poller's auth in sync (--api-key).
func (a API) SetLlamaOptions(o map[string]string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	if err := st.SetLlamaOptions(o); err != nil {
		return err
	}
	key := o["llama_api_key"]
	a.svc.mu.Lock()
	a.svc.authKey = key
	a.svc.client.SetAuthKey(key)
	a.svc.mu.Unlock()
	return nil
}

// SetMlxOptions persists the mlx-serve engine-level options map.
func (a API) SetMlxOptions(o map[string]string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetMLXOptions(o)
}

func (a API) ProcessEngineKind() string {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return ""
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return string(pm.curKind)
}

// EngineMetrics is the subset of mlx-serve's /metrics.json the dashboard
// shows (always enabled via --metrics). Numbers stay float64 — Prometheus
// gauges/counters/histogram sums are floats.
type EngineMetrics struct {
	Counters struct {
		PromptTokensTotal       float64 `json:"prompt_tokens_total"`
		PrefillTokensTotal      float64 `json:"prefill_tokens_total"`
		PrefixCacheTokensTotal  float64 `json:"prefix_cache_tokens_total"`
		GenerationTokensTotal   float64 `json:"generation_tokens_total"`
		RequestsSuccessTotal    float64 `json:"requests_success_total"`
		RequestsFailedTotal     float64 `json:"requests_failed_total"`
		RequestsCancelledTotal  float64 `json:"requests_cancelled_total"`
		RequestsRejectedTotal   float64 `json:"requests_rejected_total"`
		PrefixCacheQueriesTotal float64 `json:"prefix_cache_queries_total"`
		PrefixCacheHitsTotal    float64 `json:"prefix_cache_hits_total"`
	} `json:"counters"`
	Gauges struct {
		RequestsRunning      float64 `json:"requests_running"`
		RequestsWaiting      float64 `json:"requests_waiting"`
		RequestsPrefilling   float64 `json:"requests_prefilling"`
		GPUUtilizationPct    float64 `json:"gpu_utilization_pct"`
		MemoryMB             float64 `json:"memory_mb"`
		GenerationTokensLive float64 `json:"generation_tokens_live"`
		WeightsLiveBytes     float64 `json:"weights_live_bytes"`
		LiveKVBytes          float64 `json:"live_kv_bytes"`
		HotCacheBytes        float64 `json:"hot_cache_bytes"`
		MlxCacheBytes        float64 `json:"mlx_cache_bytes"`
		AneInt8Bytes         float64 `json:"ane_int8_bytes"`
		AneLayers            float64 `json:"ane_layers"`
		BatchedGroupSize     float64 `json:"batched_group_size"`
	} `json:"gauges"`
	Histograms struct {
		TTFT struct {
			Count float64 `json:"count"`
			Sum   float64 `json:"sum"`
		} `json:"time_to_first_token_seconds"`
		E2E struct {
			Count float64 `json:"count"`
			Sum   float64 `json:"sum"`
		} `json:"e2e_request_latency_seconds"`
		Decode struct {
			Count float64 `json:"count"`
			Sum   float64 `json:"sum"`
		} `json:"decode_time_seconds"`
		Prefill struct {
			Count float64 `json:"count"`
			Sum   float64 `json:"sum"`
		} `json:"prefill_time_seconds"`
	} `json:"histograms"`
}

// EngineMetrics fetches the managed engine's /metrics.json — meaningful for
// mlx-serve only (always on via --metrics); splash's dashboard data comes
// from /status. Returns the zero struct when the running engine is not
// mlx-serve.
func (a API) EngineMetrics() (EngineMetrics, error) {
	var m EngineMetrics
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return m, nil
	}
	pm.mu.Lock()
	isMLX := pm.curKind == EngineMLXServe && pm.engineID != ""
	pm.mu.Unlock()
	if !isMLX {
		return m, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.svc.client.do(ctx, "/metrics.json", &m); err != nil {
		return m, err
	}
	return m, nil
}

// ProcessError returns the last failure's engine output tail ("" when none) —
// the UI shows it in the load-error modal.
func (a API) ProcessError() string {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return ""
	}
	return pm.LastError()
}

// EnginePath returns the configured splash binary ("" when unset).
func (a API) EnginePath() string {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return ""
	}
	return pm.BinaryPath()
}

// EngineInfo describes the configured engine binary.
type EngineInfo struct {
	Path    string `json:"path"`
	Real    string `json:"real,omitempty"` // resolved engine binary behind a wrapper
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
	MinOS   string `json:"min_os"`  // from the Mach-O's LC_BUILD_VERSION
	Version string `json:"version"` // release.json ("1.5.0-m1") or embedded "Splash X.Y"
	Kind    string `json:"kind"`    // engine kind: splash | mlx-serve
}

// EngineDef is one selectable engine: its kind plus how the UI describes it.
type EngineDef struct {
	Kind        string `json:"kind"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Engines lists the engines the app can run, in display order.
func (a API) Engines() []EngineDef {
	return []EngineDef{
		{Kind: string(EngineSplash), Label: "Splash", Description: "The Splash runtime: launcher → native engine → HTTP server."},
		{Kind: string(EngineMLXServe), Label: "MLX-serve", Description: "The standalone native MLX server (engine/mlx-serve) with its own OpenAI/Anthropic/Ollama surface."},
		{Kind: string(EngineLlamaCpp), Label: "llama.cpp", Description: "llama-server (llama.cpp): loads GGUF models at startup, native OpenAI surface."},
	}
}

// DefaultEngine returns the general default engine kind ("" → the default).
func (a API) DefaultEngine() string {
	st, err := a.store()
	if err != nil {
		return string(EngineSplash)
	}
	return st.EngineKind()
}

// SetEngine sets the general default engine kind served to new loads.
func (a API) SetEngine(kind string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetEngineKind(kind)
}

// GetEngineOverride returns the per-model engine kind override ("" → the
// general default).
func (a API) GetEngineOverride(modelID string) (string, error) {
	st, err := a.store()
	if err != nil {
		return "", err
	}
	ovr, err := st.Overrides(modelID)
	if err != nil {
		return "", err
	}
	return stringDefault(ovr.Flags[store.OverrideEngine], ""), nil
}

// ModelEngines returns the effective preferred engine for every registered
// model. GGUF models default to llama.cpp (the priority engine for GGUF,
// with splash and mlx-serve behind it in the auto chain); explicit
// per-model overrides take precedence.
func (a API) ModelEngines() (map[string]string, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	models, err := st.Models()
	if err != nil {
		return nil, err
	}
	defaultKind := EngineKindFrom(st.EngineKind())
	out := make(map[string]string, len(models))
	for _, m := range models {
		kind := defaultKind
		ovr, ovrErr := st.Overrides(m.ID)
		if ovrErr != nil {
			return nil, ovrErr
		}
		if override := stringDefault(ovr.Flags[store.OverrideEngine], ""); override != "" {
			kind = EngineKindFrom(override)
		} else if strings.EqualFold(m.Format, "gguf") {
			kind = EngineLlamaCpp
		}
		out[m.ID] = string(kind)
	}
	return out, nil
}

// SetEngineOverride persists the per-model engine kind override.
func (a API) SetEngineOverride(modelID, kind string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	ovr, err := st.Overrides(modelID)
	if err != nil {
		return err
	}
	flags := ovr.Flags
	if flags == nil {
		flags = map[string]any{}
	}
	flags[store.OverrideEngine] = kind
	return st.SetOverride(store.Override{ModelID: modelID, Flags: flags})
}

// GetLlamaRunnerOverride returns the per-model llama.cpp runner ID ("" =
// use the general llama.cpp runner default).
func (a API) GetLlamaRunnerOverride(modelID string) (string, error) {
	st, err := a.store()
	if err != nil {
		return "", err
	}
	ovr, err := st.Overrides(modelID)
	if err != nil {
		return "", err
	}
	return stringDefault(ovr.Flags[store.OverrideLlamaRunner], ""), nil
}

// SetLlamaRunnerOverride persists a per-model llama.cpp runner ID.
func (a API) SetLlamaRunnerOverride(modelID, runnerID string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	ovr, err := st.Overrides(modelID)
	if err != nil {
		return err
	}
	flags := ovr.Flags
	if flags == nil {
		flags = map[string]any{}
	}
	if runnerID == "" {
		delete(flags, store.OverrideLlamaRunner)
	} else {
		flags[store.OverrideLlamaRunner] = runnerID
	}
	return st.SetOverride(store.Override{ModelID: modelID, Flags: flags})
}

// ModelTypes lists the model type tags the UI can attach to a model (they
// steer engine flags at launch).
func (a API) ModelTypes() []string {
	return []string{store.ModelTypeLLM, store.ModelTypeVLM, store.ModelTypeEmbeddings}
}

// GetModelType returns the per-model type tag ("" = the engine decides).
func (a API) GetModelType(modelID string) (string, error) {
	st, err := a.store()
	if err != nil {
		return "", err
	}
	ovr, err := st.Overrides(modelID)
	if err != nil {
		return "", err
	}
	return stringDefault(ovr.Flags[store.OverrideModelType], ""), nil
}

// SetModelType persists the per-model type tag.
func (a API) SetModelType(modelID, t string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	ovr, err := st.Overrides(modelID)
	if err != nil {
		return err
	}
	flags := ovr.Flags
	if flags == nil {
		flags = map[string]any{}
	}
	flags[store.OverrideModelType] = t
	return st.SetOverride(store.Override{ModelID: modelID, Flags: flags})
}

// AutoUpdateEngine reports whether auto-update checks run on startup.
func (a API) AutoUpdateEngine() bool {
	st, err := a.store()
	if err != nil {
		return true
	}
	return st.AutoUpdateEngine()
}

// SetAutoUpdateEngine persists whether auto-update checks run on startup.
func (a API) SetAutoUpdateEngine(on bool) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetAutoUpdateEngine(on)
}

// resolveBinary follows shell-script wrappers (a packaged Splash install
// ships a launcher script exec'ing its engine) up to the real Mach-O and
// reads the release.json beside the installation.
func resolveBinary(path string) (real, version string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return path, ""
	}
	// Small text file = wrapper script: follow the first absolute path it
	// execs, walking up to a release.json.
	if len(data) < 64<<10 && regexp.MustCompile(`^#![^\n]*\n`).Match(data) {
		for _, m := range regexp.MustCompile(`"(/[^"\n]+)"`).FindAllSubmatch(data, -1) {
			p := string(m[1])
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				dir := filepath.Dir(p)
				for i := 0; i < 4 && dir != "/"; i++ {
					if b, err := os.ReadFile(filepath.Join(dir, "release.json")); err == nil {
						var r struct {
							Version string `json:"version"`
						}
						if json.Unmarshal(b, &r) == nil && r.Version != "" {
							return p, r.Version
						}
					}
					dir = filepath.Dir(dir)
				}
				return p, ""
			}
		}
	}
	// Direct binary: prefer a release.json beside the installation (a
	// checkout or packaged tree carries the real version, e.g.
	// "1.7.3-m1"); without one the version is unknown — the embedded
	// "Splash X.Y" string is a build reference, not a release.
	dir := filepath.Dir(path)
	for i := 0; i < 6 && dir != "/"; i++ {
		if b, err := os.ReadFile(filepath.Join(dir, "release.json")); err == nil {
			var r struct {
				Version string `json:"version"`
			}
			if json.Unmarshal(b, &r) == nil && r.Version != "" {
				return path, r.Version
			}
		}
		dir = filepath.Dir(dir)
	}
	return path, ""
}

// ReadEngineInfo inspects the engine binary: size, modified time, the
// minimum macOS it links against (otool LC_BUILD_VERSION) and its version.
// Missing parts come back empty; never an error for a readable file. The
// kind names how the binary runs (splash via the runtime launcher, mlx-serve
// natively).
func (a API) ReadEngineInfo() (EngineInfo, error) {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return EngineInfo{}, fmt.Errorf("not ready")
	}
	path := pm.BinaryPath()
	if path == "" {
		return EngineInfo{}, nil
	}
	kind := EngineKindFrom(a.DefaultEngine())
	fi, err := os.Stat(path)
	if err != nil {
		return EngineInfo{}, err
	}
	info := EngineInfo{Path: path, Size: fi.Size(), ModTime: fi.ModTime().Format("Jan 2, 2006 15:04"), Kind: string(kind)}
	real, version := resolveBinary(path)
	if version == "" && kind == EngineMLXServe {
		// mlx-serve reports its version itself (docs/mlx-serve.md --version)
		if dir := filepath.Dir(path); dir != "" {
			version = probeMLXServeVersion(dir)
		}
	}
	info.Real = real
	info.Version = version
	if real != path {
		if rfi, err := os.Stat(real); err == nil {
			info.Size = rfi.Size()
			info.ModTime = rfi.ModTime().Format("Jan 2, 2006 15:04")
		}
	}
	if out, err := exec.Command("otool", "-l", real).Output(); err == nil {
		if m := regexp.MustCompile(`minos ([0-9.]+)`).FindSubmatch(out); m != nil {
			info.MinOS = string(m[1])
		}
	}
	return info, nil
}

// PickFolder opens the native folder picker and returns the path ("" when
// canceled).
func (a API) PickFolder() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:       "Choose a models folder",
		ButtonLabel: "Add folder",
		Directory:   true,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// BrowseEngine opens the native file picker for the splash executable and
// saves the choice.
func (a API) BrowseEngine() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:       "Choose the splash runtime launcher",
		ButtonLabel: "Choose",
		Message:     "SplashManager runs `splash serve` from this launcher; it prepares the model's target/ and draft/ directories and starts the engine. Pick the `splash` launcher at the runtime's root (not the engine binary).",
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil // canceled
	}
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return "", fmt.Errorf("process manager not ready")
	}
	if err := pm.SetBinaryPath(paths[0]); err != nil {
		return "", err
	}
	return paths[0], nil
}

// SetSplashPath configures the splash binary to run.
func (a API) SetSplashPath(path string) error {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return fmt.Errorf("process manager not ready")
	}
	return pm.SetBinaryPath(path)
}

// LaunchOptions returns the general launch options (Settings → General).
func (a API) LaunchOptions() (map[string]string, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return map[string]string{}, fmt.Errorf("store not ready")
	}
	return st.GetLaunchOptions()
}

// SaveLaunchOptions persists the general launch options.
func (a API) SaveLaunchOptions(opts map[string]string) error {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	if v := opts["resident_models"]; v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 10 {
			return fmt.Errorf("resident models must be between 1 and 10")
		}
	}
	return st.SetLaunchOptions(opts)
}

// GetOverride returns the per-model serve-option overrides.
func (a API) GetOverride(modelID string) (store.Override, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return store.Override{}, fmt.Errorf("store not ready")
	}
	return st.Overrides(modelID)
}

// SetOverride persists the per-model serve-option overrides.
func (a API) SetOverride(modelID string, flags map[string]any) error {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	return st.SetOverride(store.Override{ModelID: modelID, Flags: flags})
}

// APIConfig returns the public API settings: api_port belongs to the
// standalone router, api_key authenticates both it and the relay.
func (a API) APIConfig() (store.APIConfig, error) {
	a.svc.mu.RLock()
	srv, st := a.svc.relay, a.svc.st
	a.svc.mu.RUnlock()
	if st == nil || srv == nil {
		return store.APIConfig{}, fmt.Errorf("api server not ready")
	}
	key, _ := st.GetSetting("api_key")
	disabledS, _ := st.GetSetting("api_key_disabled")
	return store.APIConfig{Port: apiPort(st), HasKey: key != "", Key: key, Disabled: disabledS == "1"}, nil
}

// SetAPIKey sets (or clears, empty) the Bearer key and applies it to the
// relay and the router.
func (a API) SetAPIKey(key string) error {
	a.svc.mu.RLock()
	srv, st := a.svc.relay, a.svc.st
	a.svc.mu.RUnlock()
	if st == nil || srv == nil {
		return fmt.Errorf("api server not ready")
	}
	if err := st.SetSetting("api_key", key); err != nil {
		return err
	}
	if err := srv.Start(srv.Config()); err != nil {
		return err
	}
	a.svc.syncRouter()
	return nil
}

// SetAPIKeyDisabled disables (true) or enables (false) API key auth without
// deleting the stored key. When disabled, the API doesn't require the Bearer
// token. Applies immediately to the relay and the router.
func (a API) SetAPIKeyDisabled(disabled bool) error {
	a.svc.mu.RLock()
	srv, st := a.svc.relay, a.svc.st
	a.svc.mu.RUnlock()
	if st == nil || srv == nil {
		return fmt.Errorf("api server not ready")
	}
	val := "0"
	if disabled {
		val = "1"
	}
	if err := st.SetSetting("api_key_disabled", val); err != nil {
		return err
	}
	if err := srv.Start(srv.Config()); err != nil {
		return err
	}
	a.svc.syncRouter()
	return nil
}

// SetAPIPort changes the router's public API port (0 = default 8080) and
// rewrites the router state so it rebinds. The relay stays on ui_port.
func (a API) SetAPIPort(port int) error {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	if port <= 0 {
		port = 8080
	}
	old := apiPort(st)
	if err := st.SetSetting("api_port", fmt.Sprintf("%d", port)); err != nil {
		return err
	}
	a.svc.logs.Push("app", fmt.Sprintf("API port changed: %d → %d", old, port))
	a.svc.syncRouter()
	return nil
}

// poll runs one probe and updates the snapshot.
func (s *Service) poll(ctx context.Context) {
	s.mu.RLock()
	wasOnline := s.online
	s.mu.RUnlock()
	if err := s.client.Health(ctx); err != nil {
		s.mu.Lock()
		s.online, s.model, s.status, s.models, s.errStr = false, "", nil, nil, err.Error()
		s.mu.Unlock()
		if wasOnline {
			s.logs.Push("app", "splash went offline: "+err.Error())
		}
		return
	}
	st, statusErr := s.client.Status(ctx)
	models, modelsErr := s.client.Models(ctx)
	s.mu.Lock()
	s.online = true
	s.errStr = ""
	if statusErr == nil {
		s.status = st
	} else {
		s.status = nil
	}
	if modelsErr == nil {
		for i := range models {
			// the engine names served models "local/<id>" (the --model value);
			// the registry and the UI join on the bare id
			models[i].ID = strings.TrimPrefix(models[i].ID, "local/")
		}
		s.models = models
		for _, m := range models {
			if m.Served {
				s.model = m.ID
			}
		}
	}
	s.mu.Unlock()
	if !wasOnline {
		// diagnostics: show exactly what the engine reports so a served-id
		// mismatch is visible in Logs instead of a stuck "starting" badge
		if modelsErr != nil {
			s.logs.Push("app", "splash is online, /v1/models: "+modelsErr.Error())
		} else {
			ids := make([]string, 0, len(models))
			for _, m := range models {
				ids = append(ids, fmt.Sprintf("%s(served=%v)", m.ID, m.Served))
			}
			s.logs.Push("app", "splash is online, models: "+strings.Join(ids, ", "))
		}
	}
}

// RunPollLoop probes every 2 s (the official app's interval) and reports the
// snapshot through the channel until ctx is done.
func (s *Service) RunPollLoop(ctx context.Context, tick chan<- SplashState) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	s.poll(ctx)
	s.markReady()
	tick <- s.snapshot()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.poll(ctx)
			s.syncServed()
			s.markReady()
			select {
			case tick <- s.snapshot():
			case <-ctx.Done():
				return
			}
		}
	}
}

// markReady flips the managed process to "ready" once the engine reports
// the requested model as served — or once the engine's own log declares
// "Ready ·" (stage "ready"), which must not depend on the /v1/models id
// format (the process itself never knows when the engine finished loading).
func (s *Service) markReady() {
	s.mu.RLock()
	online, model, pm, models := s.online, s.model, s.pm, s.models
	s.mu.RUnlock()
	if pm == nil || pm.Serving() == "" {
		return
	}
	pm.watchReady(online)
	// mlx-serve can advertise the model as served before its blocking
	// /v1/load-model request has completed. loadMLXModel is the authority for
	// this engine and calls SetReady only after the weights are resident.
	pm.mu.Lock()
	kind := pm.curKind
	pm.mu.Unlock()
	if kind == EngineMLXServe {
		return
	}
	if online && model != "" && pm.Serving() == model {
		pm.SetReady()
		return
	}
	// llama.cpp names its model with --alias (the app's registry id) and its
	// /v1/models carries no served flag — list presence flips the attempt
	if kind == EngineLlamaCpp && online {
		for _, m := range models {
			if m.ID == pm.Serving() {
				pm.SetReady()
				return
			}
		}
	}
	if pm.LoadProgress().Stage == "ready" {
		pm.SetReady()
	}
}

// AutoLoad is the load-on-demand hook for the relay: a generation request
// arrived for modelID. Returns (reason, retry) — reason "" means the model
// is (being) served and the request can be proxied; otherwise reason is the
// 503 body text and retry says whether a Retry-After helps (the load is in
// flight). A model that is loaded but different is NOT switched on demand.
// EngineModelID maps an app registry id to the managed engine's own id for
// a currently loaded model — mlx-serve names the loaded model by its
// directory's basename; splash keeps local/<id>. "" = no mapping (the
// splash namespace applies).
func (s *Service) EngineModelID(appID string) string {
	s.mu.RLock()
	pm := s.pm
	s.mu.RUnlock()
	if pm == nil {
		return ""
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	// llama.cpp serves under the --alias (the app's id) — identity mapping,
	// no rewrite needed
	if pm.loadID == appID && pm.curKind == EngineLlamaCpp {
		return appID
	}
	if pm.loadID == appID && pm.curKind == EngineMLXServe && pm.engineID != "" {
		return pm.engineID
	}
	return ""
}

func (s *Service) AutoLoad(modelID string) (string, bool) {
	s.mu.RLock()
	pm, st := s.pm, s.st
	s.mu.RUnlock()
	if pm == nil {
		return "no engine configured", false
	}
	bare := strings.TrimPrefix(modelID, "local/")
	switch pm.Status() {
	case "ready":
		if pm.Serving() == bare {
			pm.TouchResident(bare)
			return "", false // this model: proxy as usual
		}
		if pm.curKind == EngineMLXServe && pm.ResidentLimit() > 1 {
			for _, id := range pm.ResidentModels() {
				if id == bare {
					pm.TouchResident(bare)
					return "", false
				}
			}
		}
		// limit 1 switches; limit >1 is handled below for mlx-serve
		if pm.curKind != EngineMLXServe || pm.ResidentLimit() <= 1 {
			// switch mode: let the load-on-demand hook start the requested model
		} else {
			// resident list checked; target is not resident
		}
	case "starting":
		if pm.Serving() == bare {
			return "model loading", true // this model is still loading: the relay waits
		}
		return "another model is loading (" + pm.Serving() + ")", false
	case "failed":
		if pm.Serving() == bare {
			// answer now: a retry inside the same wait would reload until its budget ends
			return "load failed — see Logs", false
		}
	}
	if st == nil {
		return "registry unavailable", false
	}
	found := false
	if ms, err := st.Models(); err == nil {
		for _, m := range ms {
			if m.ID == bare {
				found = true
				break
			}
		}
	}
	if !found {
		return "unknown model", false
	}
	s.autoMu.Lock()
	if s.autoID != "" {
		s.autoMu.Unlock()
		return "model loading", true // a load is already in flight
	}
	s.autoID = bare
	s.autoMu.Unlock()
	go func() {
		defer func() {
			s.autoMu.Lock()
			s.autoID = ""
			s.autoMu.Unlock()
		}()
		_ = pm.LoadModel(bare)
		if s.logs != nil {
			s.logs.Push("app", "auto-load "+bare+" ended: "+pm.Status())
		}
	}()
	return "model loading", true
}

// syncServed writes which model Splash serves into the registry.
func (s *Service) syncServed() {
	s.mu.RLock()
	st := s.st
	models := s.models
	s.mu.RUnlock()
	if st == nil {
		return
	}
	if err := st.ClearServed(); err != nil {
		log.Println("clear served:", err)
	}
	for _, m := range models {
		if m.Served {
			// match by id? /v1/models id may differ from path; store by id is
			// what the UI joins on, so set served by id.
			if err := st.SetServedByID(m.ID, true); err != nil {
				log.Println("served:", err)
			}
		}
	}
}

// rescanFolder walks one folder and upserts what it finds.
func (s *Service) rescanFolder(st *store.Store, folder string) error {
	ms, err := store.ScanFolder(folder)
	if err != nil {
		return err
	}
	return st.ReplaceFolderModels(folder, ms)
}

// ---- profiles (generation presets) ----

// Profiles lists every profile.
func (a API) Profiles() ([]store.Profile, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	return st.Profiles()
}

// SaveProfile inserts or updates a profile.
func (a API) SaveProfile(p store.Profile) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SaveProfile(p)
}

// DeleteProfile removes a profile and its assignments.
func (a API) DeleteProfile(id string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.DeleteProfile(id)
}

// ModelProfiles returns {modelID: profileID} assignments.
func (a API) ModelProfiles() (map[string]string, error) {
	st, err := a.store()
	if err != nil {
		return nil, err
	}
	return st.ModelProfiles()
}

// SetModelProfile assigns (or clears, with ""/"general") a model's profile.
func (a API) SetModelProfile(modelID, profileID string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetModelProfile(modelID, profileID)
}

// DefaultProfile returns the general default profile id ("" = none).
func (a API) DefaultProfile() (string, error) {
	st, err := a.store()
	if err != nil {
		return "", err
	}
	return st.GetSetting("default_profile")
}

// SetDefaultProfile sets the general default profile id ("" = none).
func (a API) SetDefaultProfile(id string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetSetting("default_profile", id)
}

// ProfileFieldSpecs exposes the editable profile field specs to the UI.
func (a API) ProfileFieldSpecs() []store.ProfileFieldSpec { return store.ProfileFieldSpecs }

// MachineMemory returns the machine's total RAM in bytes (sysctl
// hw.memsize), 0 when it cannot be read — used for the Memory-limit presets.
func (a API) MachineMemory() int64 {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0
	}
	var n int64
	if _, err := fmt.Sscanf(string(out), "%d", &n); err != nil {
		return 0
	}
	return n
}

// DataDir returns the app data dir (next to the database) for UI display.
func (a API) DataDir() string { return store.DataDir() }

// store returns the service's store or an error when not ready yet.
func (a API) store() (*store.Store, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return nil, fmt.Errorf("store not ready")
	}
	return st, nil
}
