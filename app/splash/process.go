package splash

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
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
	port, err := p.enginePort()
	if err != nil {
		return err
	}
	launchBin, launchArgs, err := launchCmd(p.binPath)
	if err != nil {
		return err
	}
	args := buildServeArgs(modelID, m.Path, ovr.Flags, gl, port)
	args = append(launchArgs, args...)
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

		// the exact argv a failed load ran with (draft, context, … flags)
		p.logf("$ %s %s", bin, strings.Join(args, " "))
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

// enginePort returns the port to serve on: the Splash URL's port when it is
// free on its host, else the next free one up to 49 ports higher. A switch
// repoints the app's connection (poller and relay) and persists splash_base,
// so the UI, the relay and the running server agree on the port.
func (p *ProcessManager) enginePort() (int, error) {
	p.svc.mu.RLock()
	base := p.svc.client.base
	p.svc.mu.RUnlock()
	port, host := 8000, "127.0.0.1"
	if parsed, err := url.Parse(base); err == nil {
		if h := parsed.Hostname(); h != "" {
			host = h
		}
		if parsed.Port() != "" {
			if n, err := strconv.Atoi(parsed.Port()); err == nil {
				port = n
			}
		}
	}
	if portFree(host, port) {
		return port, nil
	}
	for n := port + 1; n < port+50; n++ {
		if portFree(host, n) {
			scheme := "http"
			if parsed, err := url.Parse(base); err == nil && parsed.Scheme != "" {
				scheme = parsed.Scheme
			}
			p.svc.SetBase(scheme + "://" + net.JoinHostPort(host, strconv.Itoa(n)))
			_ = p.st.SetSetting("splash_base", scheme+"://"+net.JoinHostPort(host, strconv.Itoa(n)))
			p.logf("port %d in use — using %d", port, n)
			return n, nil
		}
	}
	return 0, fmt.Errorf("port %d and the next 49 are all in use", port)
}

// portFree probes whether the port can be bound. shortcut: a process that
// grabs it between the probe and the engine's bind fails loudly in the log.
func portFree(host string, port int) bool {
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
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

// launchCmd derives the runtime launch command from the configured path.
// Accepted: the runtime's `splash` wrapper script, its `install/launcher.py`,
// the native engine binary (`engine/splash` or `build/splash`), a runtime root
// directory, or a Splash.app bundle. The engine (Mach-O, serve-native) speaks
// only the SPLH pipe protocol and cannot serve HTTP alone — every launch goes
// through the runtime's launcher.py (it prepares target/ + draft/ and spawns
// the engine), exactly like the official Splash.app does.
func launchCmd(path string) (string, []string, error) {
	root, wrapper, err := runtimeRoot(path)
	if err != nil {
		return "", nil, err
	}
	if wrapper != "" {
		return wrapper, nil, nil // the shell wrapper resolves its own python
	}
	py, err := pythonFor(root)
	if err != nil {
		return "", nil, err
	}
	return py, []string{"-u", filepath.Join(root, "install", "launcher.py")}, nil
}

// runtimeRoot finds the runtime root for a configured path and the `splash`
// wrapper inside it when there is one.
func runtimeRoot(path string) (root, wrapper string, err error) {
	if resolved, e := filepath.EvalSymlinks(path); e == nil {
		path = resolved
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	switch {
	case fi.IsDir():
		root = path
		if strings.HasSuffix(path, ".app") {
			root = filepath.Join(path, "Contents", "Resources", "splash")
		}
	default:
		switch base := filepath.Base(path); {
		case base == "launcher.py": // <root>/install/launcher.py
			root = filepath.Dir(filepath.Dir(path))
		case !isMachO(path): // the shell wrapper at the runtime root
			root = filepath.Dir(path)
		default: // the native engine: <root>/{engine,build}/splash
			root = filepath.Dir(filepath.Dir(path))
		}
	}
	if _, err := os.Stat(filepath.Join(root, "install", "launcher.py")); err != nil {
		return "", "", fmt.Errorf("%s: no install/launcher.py under %s — point at a Splash runtime (its `splash` launcher, install/launcher.py, the engine binary, the runtime root, or Splash.app)", path, root)
	}
	w := filepath.Join(root, "splash")
	if fi, err := os.Stat(w); err == nil && fi.Mode().IsRegular() && !isMachO(w) {
		wrapper = w
	}
	return root, wrapper, nil
}

// pythonFor picks a Python for launcher.py: the checkout's venv, the runtime's
// vendored CPython, then a system 3.12–3.14 (the wrapper's own order). Each
// candidate is probed — a broken binary (e.g. one macOS kills on exec) falls
// through to the next instead of failing the launch.
func pythonFor(root string) (string, error) {
	candidates := []string{
		filepath.Join(root, ".venv", "bin", "python"),
		filepath.Join(root, "python", "bin", "python3"),
	}
	if p, err := exec.LookPath("python3.13"); err == nil {
		candidates = append(candidates, p)
	}
	if p, err := exec.LookPath("python3"); err == nil {
		candidates = append(candidates, p)
	}
	if p, err := exec.LookPath("python3.12"); err == nil {
		candidates = append(candidates, p)
	}
	if p, err := exec.LookPath("python3.14"); err == nil {
		candidates = append(candidates, p)
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		probe := exec.Command(p, "-c", "import sys; raise SystemExit(not ((3, 12) <= sys.version_info[:2] < (3, 15)))")
		if probe.Run() == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no working Python 3.12–3.14 to run the runtime's launcher (install Python, or use a runtime that bundles one)")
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
