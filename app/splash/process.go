package splash

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"splashmanager/store"
)

// generalLaunchFlag maps a launch_options key to the serve-native flag.
// Positionals are handled separately.
func generalLaunchFlag(k string) string {
	switch k {
	case "max_memory":
		return "" // positional — handled via buildArgs
	case "max_cache_disk":
		return "" // positional
	default:
		return "--" + strings.Replace(k, "_", "-", -1)
	}
}

// ProcessManager owns the `splash serve` subprocess (subtask 4). Splash has
// no load/unload HTTP API: loading a model = (re)starting the server with
// that model; unloading = soft release, then termination.
type ProcessManager struct {
	svc     *Service
	st      *store.Store
	binPath string // path to the splash binary (setting splash_path)

	mu      sync.Mutex
	cmd     *exec.Cmd
	loadID  string // model id being served, "" when none
	status  string // stopped | starting | ready | failed
	lastErr string // last failure's engine output tail (for the UI error modal)
	cancel  context.CancelFunc
	quit    chan struct{}
	logSink func(line string)
}

func NewProcessManager(svc *Service, st *store.Store) *ProcessManager {
	p := &ProcessManager{svc: svc, st: st, status: "stopped"}
	if v, _ := st.GetSetting("splash_path"); v != "" {
		p.binPath = v
	}
	return p
}

// SetLogSink registers the engine output sink (source, line).
func (p *ProcessManager) SetLogSink(fn func(line string)) { p.logSink = fn }

// BinaryPath returns the configured splash executable.
func (p *ProcessManager) BinaryPath() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.binPath
}

// SetBinaryPath sets the splash executable used by future loads.
func (p *ProcessManager) SetBinaryPath(path string) error {
	p.mu.Lock()
	p.binPath = path
	p.mu.Unlock()
	return p.st.SetSetting("splash_path", path)
}

// Status returns the process state: stopped | starting | ready | failed.
func (p *ProcessManager) Status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// LastError returns the last failure's engine output tail ("" when none).
func (p *ProcessManager) LastError() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastErr
}

// Serving returns the model id currently requested to serve.
func (p *ProcessManager) Serving() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loadID
}

// LoadModel (re)starts the server with the model id from the registry.
// Restart-on-failure with backoff, up to 2 consecutive failures before
// giving up (the docs' quarantine pattern, simplified).
func (p *ProcessManager) LoadModel(modelID string) error {
	m, err := p.modelByID(modelID)
	if err != nil {
		return err
	}
	if p.binPath == "" {
		return fmt.Errorf("splash binary path not configured (Settings → Engine)")
	}
	ovr, err := p.st.Overrides(modelID)
	if err != nil {
		log.Println("overrides:", err)
	}
	gl, err := p.st.GetLaunchOptions()
	if err != nil {
		log.Println("launch options:", err)
	}
	port := 8000
	p.svc.mu.RLock()
	base := p.svc.client.base
	p.svc.mu.RUnlock()
	if parsed, err := url.Parse(base); err == nil && parsed.Port() != "" {
		if n, err := strconv.Atoi(parsed.Port()); err == nil {
			port = n
		}
	}
	launchBin, err := launcherFor(p.binPath)
	if err != nil {
		return err
	}
	args := buildServeArgs(modelID, m.Path, ovr.Flags, gl, port)
	p.mu.Lock()
	p.loadID = modelID
	p.status = "starting"
	p.lastErr = ""
	bin := launchBin
	p.mu.Unlock()

	p.stop()

	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.cmd, p.cancel, p.quit = nil, cancel, make(chan struct{})
	quit := p.quit
	p.mu.Unlock()

	go p.run(bin, args, ctx, quit)
	return nil
}

// UnloadModel stops the server, trying the soft path first
// (POST /v1/memory/release frees weights while idle; 409 if busy — but a
// full model switch needs the process gone either way).
func (p *ProcessManager) UnloadModel() error {
	p.mu.Lock()
	p.loadID = ""
	p.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = p.svc.client.Release(ctx) // soft unload if a server is up

	p.stop()
	return nil
}

// stop kills any current process.
func (p *ProcessManager) stop() {
	p.mu.Lock()
	cmd, cancel, quit := p.cmd, p.cancel, p.quit
	p.cmd, p.cancel = nil, nil
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if quit != nil {
		close(quit)
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}
}

// run starts `splash serve --model <dir>` and supervises it: backoff
// restarts (1 s, 2 s, 4 s…), give up after 2 consecutive failures, status
// transitions surfaced through Service state.
func (p *ProcessManager) run(bin string, args []string, ctx context.Context, quit chan struct{}) {
	backoff := time.Second
	failures := 0
	for {
		if err := ctx.Err(); err != nil {
			return
		}
		select {
		case <-quit:
			p.mu.Lock()
			p.status = "stopped"
			p.mu.Unlock()
			return
		default:
		}

		cmd := exec.CommandContext(ctx, bin, args...)
		// ensure the cache dir exists (the engine may expect it)
		for i, a := range args {
			if a == "--cache-dir" && i+1 < len(args) {
				_ = os.MkdirAll(args[i+1], 0o755)
			}
		}
		// downloads (model + family draft) land in the app's data dir,
		// not ~/.cache/huggingface — the app keeps everything under
		// ~/splashmanager. An HF_HUB_CACHE already in the environment wins.
		if os.Getenv("HF_HUB_CACHE") == "" {
			hf := filepath.Join(store.DataDir(), "hf-cache")
			_ = os.MkdirAll(hf, 0o755)
			cmd.Env = append(os.Environ(), "HF_HUB_CACHE="+hf)
		}
		// the engine's stdout/stderr streams line-by-line into the log
		// sink, and a small tail ring keeps the last failure's output for
		// the UI error modal (the buffer is never reset under a reader).
		tail := newTailBuf(2000)
		pr, pw := io.Pipe()
		cmd.Stdout = io.MultiWriter(pw, tail)
		cmd.Stderr = io.MultiWriter(pw, tail)
		done := make(chan struct{})
		go p.streamLogs(pr, quit, done)
		p.mu.Lock()
		p.cmd = cmd
		p.status = "starting"
		p.mu.Unlock()

		startErr := cmd.Start()
		if startErr != nil {
			log.Println("splash start:", startErr)
			p.logf("failed to start splash: %v", startErr)
			p.mu.Lock()
			p.status = "failed"
			p.lastErr = startErr.Error()
			p.mu.Unlock()
			failures++
			if failures >= 2 {
				return
			}
			select {
			case <-quit:
				return
			case <-time.After(backoff):
			}
			backoff *= 2
			continue
		}
		err := cmd.Wait()
		_ = pw.Close() // ends the streaming scanner
		<-done
		if ctx.Err() != nil {
			return // intentional stop
		}
		out := tail.String()
		if err != nil {
			log.Println("splash exited:", err)
			p.logf("splash exited: %v", err)
		}
		failures++
		p.mu.Lock()
		p.status = "failed"
		p.lastErr = out
		p.mu.Unlock()
		if failures >= 2 {
			return
		}
		select {
		case <-quit:
			return
		case <-time.After(backoff):
		}
		backoff *= 2
	}
}

// logf pushes a formatted app-side line to the log sink (no-op without one).
func (p *ProcessManager) logf(format string, a ...any) {
	if p.logSink != nil {
		p.logSink(fmt.Sprintf(format, a...))
	}
}

// streamLogs feeds the engine's output to the log sink one line at a time
// (no mid-line splits, no duplicates) until the pipe closes or the process
// is stopped, then closes done.
func (p *ProcessManager) streamLogs(r io.Reader, quit chan struct{}, done chan struct{}) {
	defer close(done)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		select {
		case <-quit:
			return
		default:
		}
		if p.logSink != nil {
			p.logSink(sc.Text())
		}
	}
}

// tailBuf keeps the last n bytes written (mutex-guarded; the reader never
// races a reset).
type tailBuf struct {
	mu   sync.Mutex
	max  int
	buf  []byte
	full bool
}

func newTailBuf(max int) *tailBuf { return &tailBuf{max: max} }

func (t *tailBuf) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	for len(t.buf) > t.max {
		cut := len(t.buf) - t.max
		if i := bytes.IndexByte(t.buf[:cut+1], '\n'); i >= 0 && i < cut {
			cut = i + 1 // keep whole lines
		} else {
			cut = len(t.buf) - t.max
		}
		t.buf = t.buf[cut:]
	}
	return len(b), nil
}

func (t *tailBuf) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// serveFlags maps a launch_options / override key to its `splash serve`
// flag (docs/server.md server options). Keys absent here are not passed —
// an unknown option makes the launcher refuse the start.
var serveFlags = map[string]string{
	"max_memory":              "--max-memory",
	"max_cache_disk":          "--max-cache-disk",
	"max_cache_disk_writes":   "--max-cache-disk-writes",
	"cache_dir":               "--cache-dir",
	"persistent_cache":        "--persistent-cache",
	"idle_release":            "--idle-release",
	"relaunch_context":        "", // serve-native-only; serve refuses it
	"ane":                     "", // special: "off" → --disable-ane
	"idle_sleep":              "", // special: "allow" → --allow-idle-sleep
	"kv_format":               "--kv-format",
	"state_format":            "--state-format",
	"cached_states":           "--cached-states",
	"ple_memory":              "--ple-memory",
	"expert_memory":           "--expert-memory",
	"sparse_kv_memory":        "--sparse-kv-memory",
	"verify_rows":             "--verify-rows",
	"prefill_mode":            "--prefill-mode",
	"prefill_bound_ms":        "--prefill-bound-ms",
	"prefill_bound_scope":     "--prefill-bound-scope",
	"contended_prefill_rows":  "--contended-prefill-rows",
	"decode_share":            "--decode-share",
	"max_image_patches":       "--max-image-pixels",
	"max_concurrent_requests": "--max-concurrent-requests",
	"activations":             "--activations",
	"ane_ffn_share":           "--ane-ffn-share",
	"ane_ffn_minimum_rows":    "--ane-ffn-minimum-rows",
	"kv_window_trim":          "--kv-window-trim",
}

// buildServeArgs renders the `splash serve` argv for a model: source options
// first (launcher prepares target/ + draft/), then general and per-model
// flags in the serve options' vocabulary. modelID becomes the API model name
// as local/<id>.
func buildServeArgs(modelID, modelPath string, overrideFlags map[string]any, launchOpts map[string]string, port int) []string {
	args := []string{
		"serve",
		"--model", "local/" + modelID,
		"--model-dir", modelPath,
		"--port", strconv.Itoa(port),
	}
	// offline unless the user allows downloads (first launch then fetches the
	// model and its family's DFlash2 draft from the Hub)
	if launchOpts["allow_downloads"] != "on" {
		args = append(args, "--offline")
	}

	// merged options: general launch options overridden by per-model values.
	get := func(k string) string {
		if v := stringDefault(overrideFlags[k], ""); v != "" {
			return v
		}
		return launchOpts[k]
	}

	// special mappings
	if get("idle_sleep") == "allow" {
		args = append(args, "--allow-idle-sleep")
	}
	if get("ane") == "off" {
		args = append(args, "--disable-ane")
	}
	// per-model draft: a local DFlash2 draft directory (empty = the family's
	// released draft from the HF cache).
	if d := get(store.OverrideDraftPath); d != "" {
		args = append(args, "--draft-model", d)
	}
	// max context: per-model only (a per-request-agnostic engine setting).
	if v := stringDefault(overrideFlags[store.OverrideMaxContext], ""); v != "" && v != "auto" {
		args = append(args, "--max-context", v)
	}

	// everything else by name, sorted for deterministic argv
	keys := make([]string, 0, len(serveFlags))
	for k := range serveFlags {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		flag := serveFlags[k]
		if flag == "" {
			continue
		}
		v := get(k)
		if k == "cache_dir" {
			if get("persistent_cache") != "on" {
				continue // --cache-dir requires --persistent-cache on
			}
			if v == "" {
				v = filepath.Join(store.DataDir(), "cache") // next to the database
			}
		}
		if v == "" {
			continue
		}
		if k == "persistent_cache" && v != "on" {
			continue // serve's default is off; only "on" needs the flag
		}
		args = append(args, flag, v)
	}
	return args
}

// launcherFor derives the runtime launcher from the configured path. The
// native engine is a Mach-O named splash (usually under <root>/engine/);
// the runtime launcher is a script named splash at the checkout/install
// root, which prepares target/ and draft/ before the engine runs.
func launcherFor(bin string) (string, error) {
	if fi, err := os.Stat(bin); err != nil {
		return "", err
	} else if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a file", bin)
	}
	if !isMachO(bin) {
		return bin, nil // a script (or non-Mach-O) = the runtime launcher
	}
	candidate := filepath.Join(filepath.Dir(filepath.Dir(bin)), "splash")
	if fi, err := os.Stat(candidate); err == nil && !fi.IsDir() && !isMachO(candidate) {
		return candidate, nil
	}
	return "", fmt.Errorf("%s is the native engine; pick the runtime's `splash` launcher (its checkout/install root) — it prepares the model's target/ and draft/ before the engine runs", bin)
}

// isMachO reports whether the file starts with a Mach-O magic number.
func isMachO(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [4]byte
	if _, err := f.Read(magic[:]); err != nil {
		return false
	}
	// 64/32-bit, little/big endian
	switch string(magic[:]) {
	case "\xcf\xfa\xed\xfe", "\xca\xfe\xba\xbe", "\xce\xfa\xed\xfe", "\xfe\xed\xfa\xcf":
		return true
	}
	return false
}

// stringDefault renders a flag value (numbers arrive as float64 from JSON).
func stringDefault(v any, def string) string {
	if v == nil {
		return def
	}
	switch t := v.(type) {
	case string:
		if t == "" {
			return def
		}
		return t
	case float64:
		if t == 0 {
			return def
		}
		return fmt.Sprintf("%g", t)
	default:
		return fmt.Sprint(v)
	}
}

func (p *ProcessManager) modelByID(id string) (store.Model, error) {
	ms, err := p.st.Models()
	if err != nil {
		return store.Model{}, err
	}
	for _, m := range ms {
		if m.ID == id {
			return m, nil
		}
	}
	return store.Model{}, fmt.Errorf("unknown model: %s", id)
}
