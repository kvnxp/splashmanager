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
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"splashmanager/routerd"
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
	// api_key_disabled = "1" means auth is off even though a key is stored.
	disabled, _ := st.GetSetting("api_key_disabled")
	if disabled == "1" {
		key = ""
	}
	out.APIKey = key
	out.Port = apiPort(st)
	out.UIPort = uiPort(st)
	out.DevURL = devURL(st)
	if v, _ := st.GetSetting("log_request_bodies"); v == "1" {
		out.CaptureBodies = true
	}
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
// fresh one (by re-executing this binary with --splashrouter), then syncs
// the state. Spawn failures are logged, not fatal — the app keeps running
// (the API port simply has no listener).
func (rc *RouterCtl) EnsureRunning() {
	rc.Sync()
	rc.mu.Lock()
	rc.lastEnsure = time.Now()
	rc.mu.Unlock()
	if rc.adoptExisting() == adopted {
		rc.pushLog(fmt.Sprintf("router: adopted the router left by a previous session — API on port %d",
			rc.State().Port))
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
	switch rc.adoptExisting() {
	case adopted:
		rc.mu.Lock()
		rc.failStreak = 0
		rc.mu.Unlock()
		return
	case adoptStale: // leftover from another build killed; replace it now
		rc.mu.Lock()
		rc.failStreak = 0
		rc.mu.Unlock()
		rc.spawn()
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

// spawn starts a fresh router daemon (detached, own process group) by
// re-executing this same binary with --splashrouter: the daemon code ships
// inside the app (package routerd), so the spawn works from any working
// directory — a production .app bundle has no bin/ next to it. Its output
// goes to <DataDir>/router.log instead of the app's pipes: the daemon
// outlives the app, and inheriting a dead pipe would lose (or, on a
// full write error, take down) its logs.
func (rc *RouterCtl) spawn() {
	self, err := os.Executable()
	if err != nil {
		rc.pushLog("router: spawn failed: " + err.Error())
		return
	}
	cmd := exec.Command(self, "--splashrouter", "-state", routerstate.Path())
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
	rc.pushLog(fmt.Sprintf("router: started (pid %d) — API on port %d",
		cmd.Process.Pid, rc.State().Port))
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

// adoptResult is the outcome of probing the API port for a leftover router.
type adoptResult int

const (
	adoptNone  adoptResult = iota // nothing answers on the API port
	adopted                       // a router of this build is serving
	adoptStale                    // a leftover from another build was killed; spawn ours
)

// staleBuild reports whether a leftover daemon advertising build theirs
// is not this build. A daemon from this binary always advertises its ID
// when ours is known, so a missing header means a pre-build-ID daemon —
// stale too. Only an ID-less app (ours == "") adopts blindly.
func staleBuild(ours, theirs string) bool {
	return ours != "" && theirs != ours
}

// adoptExisting probes the API port for a router left by a previous app
// session. One built from this same binary is adopted. A leftover from
// another build is killed so the caller spawns this build's daemon
// instead — it would otherwise keep serving indefinitely (it outlives
// the app while an engine runs) and never pick up router fixes.
func (rc *RouterCtl) adoptExisting() adoptResult {
	st := rc.State()
	client := &http.Client{Timeout: 400 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", st.Port))
	if err != nil {
		return adoptNone
	}
	defer resp.Body.Close()
	if resp.Header.Get("X-Splashrouter") != "splashrouter" {
		return adoptNone
	}
	theirs := resp.Header.Get("X-Splashrouter-Build")
	if ours := routerd.BuildID(); staleBuild(ours, theirs) {
		rc.pushLog(fmt.Sprintf("router: leftover daemon is build %q, this app is %q — replacing it", theirs, ours))
		killListener(st.Port)
		waitPortFree(st.Port)
		return adoptStale
	}
	return adopted
}

// killListener terminates whoever listens on the API port (the stale
// daemon adoptExisting just identified by its /health build header),
// freeing the port for our own spawn. Best-effort.
func killListener(port int) {
	out, err := exec.Command("lsof", "-tiTCP:"+strconv.Itoa(port), "-sTCP:LISTEN").Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		if pid, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && pid > 0 {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
}

// waitPortFree polls until nothing accepts on the port (the killed
// daemon's socket closing) or ~1 s passes, whichever comes first.
func waitPortFree(port int) {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	for range 10 {
		conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err != nil {
			return
		}
		conn.Close()
		time.Sleep(100 * time.Millisecond)
	}
}

func (rc *RouterCtl) pushLog(line string) {
	if rc.logf != nil {
		rc.logf("router", line)
	}
}
