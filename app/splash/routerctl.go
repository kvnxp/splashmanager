// RouterController manages the standalone splashrouter daemon: it keeps
// ~/splashmanager/router.json in sync with the engine lifecycle and the
// API settings, spawns the router detached when none is running, and
// applies the quit rule — closing the app with no active engine closes
// the router; with a live engine the router stays (and exits on its own
// once the engine is gone and the app with it).
package splash

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"splashmanager/routerstate"
	"splashmanager/store"
)

// RouterDevURL is the fallback web-proxy target when no Vite port is
// registered (production builds have no Vite — the router answers 404).
const RouterDevURL = "http://localhost:5173"

// RouterCtl owns the router lifecycle.
type RouterCtl struct {
	svc  *Service
	logf func(source, line string)

	mu         sync.Mutex
	cmd        *exec.Cmd
	done       chan struct{} // closed when the owned daemon is reaped
	owned      bool          // we spawned it (vs adopted a leftover from a past session)
	last       string
	lastEnsure time.Time
	failStreak int
}

// NewRouterCtl builds the controller for a service and hooks it into the
// settings mutations that must rebind the router immediately.
func NewRouterCtl(svc *Service, logf func(source, line string)) *RouterCtl {
	return &RouterCtl{svc: svc, logf: logf}
}

// EngineRunning reports whether the managed engine process is alive right
// now (the persisted engine_pid names a live splash process).
func (s *Service) EngineRunning() bool {
	s.mu.RLock()
	st := s.st
	s.mu.RUnlock()
	if st == nil {
		return false
	}
	pidStr, _ := st.GetSetting("engine_pid")
	if pidStr == "" {
		return false
	}
	pid, err := strconv.Atoi(pidStr)
	if err != nil {
		return false
	}
	return isSplashProcess(pid)
}

// EngineRunning reports whether the managed engine is alive (delegates to
// the service).
func (rc *RouterCtl) EngineRunning() bool { return rc.svc.EngineRunning() }

// State builds the router state from the settings and the live engine.
func (rc *RouterCtl) State() routerstate.State {
	s := rc.svc
	s.mu.RLock()
	st := s.st
	s.mu.RUnlock()
	out := routerstate.State{
		EngineBase:  s.RelayBase(),
		EngineAlive: rc.EngineRunning(),
		DevURL:      RouterDevURL,
		UIPort:      8090,
		AppPID:      os.Getpid(),
	}
	if st == nil {
		return out
	}
	if model, _ := st.GetSetting("engine_model"); model != "" {
		out.LoadedModel = model
		out.EngineID = s.EngineModelID(model)
	}
	key, _ := st.GetSetting("api_key")
	out.APIKey = key
	out.Port = apiPort(st)
	out.UIPort = uiPort(st)
	out.DevURL = devURL(st)
	var ifaces []Iface
	if raw, _ := st.GetSetting("api_interfaces"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &ifaces)
	}
	for _, f := range ifaces {
		if f.IP != "" {
			out.Addrs = append(out.Addrs, f.IP)
		}
	}
	return out
}

// apiPort reads the api_port setting (default 8080).
func apiPort(st *store.Store) int {
	raw, _ := st.GetSetting("api_port")
	port, err := strconv.Atoi(raw)
	if err != nil || port <= 0 {
		return 8080
	}
	return port
}

// uiPort reads the ui_port setting (default 8090): the embedded relay the
// router proxies the browser bridge paths (/rpc, /events, /auth, /shim.js)
// to, so the Vite page works in a regular browser.
func uiPort(st *store.Store) int {
	raw, _ := st.GetSetting("ui_port")
	port, err := strconv.Atoi(raw)
	if err != nil || port <= 0 {
		return 8090
	}
	return port
}

// devURL builds the router's web-proxy target from the vite_port setting —
// the port the dev Vite bound on its first run (devport.ts registers it in
// the same DB). No setting (production, or Vite never ran): the fallback.
func devURL(st *store.Store) string {
	raw, _ := st.GetSetting("vite_port")
	port, err := strconv.Atoi(raw)
	if err != nil || port <= 0 {
		return RouterDevURL
	}
	return fmt.Sprintf("http://localhost:%d", port)
}

// Sync writes the state file when its content changed (cheap enough to
// call from the 2 s poll loop).
func (rc *RouterCtl) Sync() {
	st := rc.State()
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	rc.mu.Lock()
	if string(b) == rc.last {
		rc.mu.Unlock()
		return
	}
	rc.last = string(b)
	rc.mu.Unlock()
	if err := routerstate.Write(st); err != nil {
		rc.pushLog("router state write failed: " + err.Error())
	}
}

// EnsureRunning adopts a router left by a previous session or spawns a
// fresh one, then syncs the state. Missing binary: logged, not fatal —
// the app keeps running (the API port simply has no listener).
func (rc *RouterCtl) EnsureRunning() {
	rc.Sync()
	rc.mu.Lock()
	rc.lastEnsure = time.Now()
	rc.mu.Unlock()
	if rc.adoptExisting() {
		rc.pushLog("router: adopted the router left by a previous session")
		return
	}
	rc.spawn()
}

// EnsurePeriodic keeps the router alive for the whole session: at most
// every 10 s it checks the API port and respawns the daemon when nothing
// answers, so a crash or an external kill self-heals without an app
// restart. Two consecutive failed probes are required before spawning —
// a router rebinding after an api_port change is briefly unreachable,
// and a second daemon would race it for the new address.
func (rc *RouterCtl) EnsurePeriodic() {
	rc.mu.Lock()
	if time.Since(rc.lastEnsure) < 10*time.Second {
		rc.mu.Unlock()
		return
	}
	rc.lastEnsure = time.Now()
	cmd, owned, done := rc.cmd, rc.owned, rc.done
	rc.mu.Unlock()
	if owned && cmd != nil {
		select {
		case <-done: // our daemon died: fall through and respawn
		default: // still running (or about to be reaped — next tick)
			return
		}
	}
	if rc.adoptExisting() {
		rc.mu.Lock()
		rc.failStreak = 0
		rc.mu.Unlock()
		return
	}
	rc.mu.Lock()
	rc.failStreak++
	streak := rc.failStreak
	rc.mu.Unlock()
	if streak < 2 {
		return
	}
	rc.mu.Lock()
	rc.failStreak = 0
	rc.mu.Unlock()
	rc.spawn()
}

// spawn starts a fresh router daemon (detached, own process group). Its
// output goes to <DataDir>/router.log instead of the app's pipes: the
// daemon outlives the app, and inheriting a dead pipe would lose (or, on
// a full write error, take down) its logs.
func (rc *RouterCtl) spawn() {
	bin, err := rc.resolveBin()
	if err != nil {
		rc.pushLog("router: " + err.Error() +
			" — build it with `go build -o bin/splashrouter ./cmd/splashrouter`")
		return
	}
	cmd := exec.Command(bin, "-state", routerstate.Path())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if f, err := os.OpenFile(filepath.Join(store.DataDir(), "router.log"),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		cmd.Stdout, cmd.Stderr = f, f
		defer f.Close() // dups into the child; safe once Start succeeded
	}
	if err := cmd.Start(); err != nil {
		rc.pushLog("router: spawn failed: " + err.Error())
		return
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	rc.mu.Lock()
	rc.cmd, rc.owned, rc.done = cmd, true, done
	rc.mu.Unlock()
	rc.pushLog("router: started " + bin + " (pid " + strconv.Itoa(cmd.Process.Pid) + ")")
}

// StopIfIdle applies the quit rule: with no engine running, the router
// this app spawned is killed; with a live engine it stays and keeps
// serving (it exits by itself once the engine is gone).
func (rc *RouterCtl) StopIfIdle() {
	if rc.EngineRunning() {
		return
	}
	rc.mu.Lock()
	cmd, owned := rc.cmd, rc.owned
	rc.cmd, rc.owned = nil, false
	rc.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	if owned {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		rc.pushLog("router: stopped (no engine at quit)")
		return
	}
	// adopted: no pid of our own — leave it; its exit rule (app gone +
	// engine unreachable) fires within seconds
}

// adoptExisting reports whether a splashrouter already answers on the API
// port (a leftover from a previous app session with a live engine).
func (rc *RouterCtl) adoptExisting() bool {
	st := rc.State()
	client := &http.Client{Timeout: 400 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", st.Port))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.Header.Get("X-Splashrouter") == "splashrouter"
}

// resolveBin finds the router binary: the router_path setting, then
// ./bin/splashrouter under the working dir, then <DataDir>/bin, then PATH.
func (rc *RouterCtl) resolveBin() (string, error) {
	s := rc.svc
	s.mu.RLock()
	st := s.st
	s.mu.RUnlock()
	if st != nil {
		if p, _ := st.GetSetting("router_path"); p != "" {
			if _, err := os.Stat(p); err == nil {
				return p, nil
			}
		}
	}
	cwd, _ := os.Getwd()
	for _, cand := range []string{
		filepath.Join(cwd, "bin", "splashrouter"),
		filepath.Join(store.DataDir(), "bin", "splashrouter"),
	} {
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	if p, err := exec.LookPath("splashrouter"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("splashrouter binary not found")
}

func (rc *RouterCtl) pushLog(line string) {
	if rc.logf != nil {
		rc.logf("router", line)
	}
}
