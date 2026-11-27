package splash

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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
	args := buildServeArgs(m.Path, ovr.Flags, gl)
	p.mu.Lock()
	p.loadID = modelID
	p.status = "starting"
	bin := p.binPath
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
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if p.logSink != nil {
			// stream lines as they finish; a full tailer is subtask 9
		}
		p.mu.Lock()
		p.cmd = cmd
		p.status = "starting"
		p.mu.Unlock()

		startErr := cmd.Start()
		if startErr != nil {
			log.Println("splash start:", startErr)
			p.mu.Lock()
			p.status = "failed"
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
		p.logLines(&out, quit)

		err := cmd.Wait()
		if ctx.Err() != nil {
			return // intentional stop
		}
		if err != nil {
			log.Println("splash exited:", err)
		}
		failures++
		p.mu.Lock()
		p.status = "failed"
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

// logLines drains the command's output into the log sink until quit.
func (p *ProcessManager) logLines(out *bytes.Buffer, quit chan struct{}) {
	// Buffer-drain approximation for now; the streaming tailer is subtask 9.
	go func() {
		for {
			select {
			case <-quit:
				if p.logSink != nil && out.Len() > 0 {
					p.logSink(out.String())
				}
				return
			case <-time.After(2 * time.Second):
				if p.logSink != nil && out.Len() > 0 {
					p.logSink(out.String())
					out.Reset()
				}
			}
		}
	}()
}

// buildServeArgs renders the full serve-native argv: positionals plus every
// non-empty option. Positionals first: MODEL_DIRECTORY MAX_CONTEXT|auto
// MAX_MEMORY_BYTES|auto [MAX_CACHE_DISK_BYTES].
func buildServeArgs(modelPath string, overrideFlags map[string]any, launchOpts map[string]string) []string {
	ctx := stringDefault(overrideFlags[store.OverrideMaxContext], "auto")
	// scalar values may arrive as float64 (numbers) or string.
	maxMem := launchOpts["max_memory"]
	if maxMem == "" {
		maxMem = "auto"
	}
	args := []string{"serve-native", modelPath, ctx, maxMem}
	cacheDisk := launchOpts["max_cache_disk"]
	if cacheDisk != "" {
		args = append(args, cacheDisk)
	}
	// General flags — only keys the real binary accepts are passed through;
	// positionals and empty values are skipped.
	known := map[string]bool{
		"idle_sleep": true, "relaunch_context": true, "ane": true,
		"verify_rows": true, "prefill_mode": true, "prefill_bound_ms": true,
		"prefill_bound_scope": true, "contended_prefill_rows": true,
		"decode_share": true, "max_image_patches": true,
		"max_cache_disk_writes": true, "persistent_cache": true, "cache_dir": true,
	}
	keys := make([]string, 0, len(launchOpts))
	for k := range launchOpts {
		if k == "max_memory" || k == "max_cache_disk" || k == "cache_dir" || k == "persistent_cache" {
			continue
		}
		if !known[k] {
			continue
		}
		if v := launchOpts[k]; v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		flag := generalLaunchFlag(k)
		if flag == "" {
			continue
		}
		args = append(args, flag, launchOpts[k])
	}
	// Per-model flags — every key here must match a flag in the real binary's
	// usage string (unknown flags are not passed through).
	overrideKeys := []string{
		store.OverrideExpertMem, store.OverridePleMem,
		store.OverrideIdleRelease,
		store.OverrideKVFormat, store.OverrideStateFormat,
	}
	for _, k := range overrideKeys {
		if v := stringDefault(overrideFlags[k], ""); v != "" {
			args = append(args, "--"+strings.Replace(k, "_", "-", -1), v)
		}
	}
	// The engine rejects --cache-dir unless --persistent-cache is on. When the
	// user turns the SSD cache off, no cache dir is passed either; otherwise
	// cache dir always applies (empty = the app data dir's cache/, next to the
	// database).
	if launchOpts["persistent_cache"] == "off" {
		args = append(args, "--persistent-cache", "off")
	} else {
		args = append(args, "--persistent-cache", "on")
		cacheDir := launchOpts["cache_dir"]
		if cacheDir == "" {
			cacheDir = filepath.Join(store.DataDir(), "cache")
		}
		args = append(args, "--cache-dir", cacheDir)
	}
	return args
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
