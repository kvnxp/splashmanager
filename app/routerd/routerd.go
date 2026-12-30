// Package routerd is the standalone API router: a small background daemon
// decoupled from the SplashManager app. It owns the API port (setting
// api_port) and survives app quit while an engine is active. The app
// binary re-execs itself with --splashrouter to run this daemon (see
// RouterCtl.spawn), so the router ships inside the app and the spawn works
// from any working directory; cmd/splashrouter stays as a thin standalone
// binary over the same code.
//
// Routes:
//
//	GET  /            → the Vite dev server when it runs (HTML responses get
//	                    the browser bridge shim injected), else the relay's
//	                    built UI (production)
//	GET  /health      → liveness (answers even with no engine)
//	GET  /ready       → the managed engine's readiness
//	GET  /models,
//	     /v1/models   → the app's SQLite registry (read-only)
//	/rpc, /events,
//	/auth, /shim.js   → the embedded relay (ui_port): the web bridge that
//	                    lets the Vite page talk to Go in a regular browser
//	/logs/requests    → the captured API request ring (Bearer-authed);
//	/.../clear        → empties it
//	everything else   → streamed to the managed engine (OpenAI + Anthropic
//	                    dialects), with the model-id rewrite and profile
//	                    injection the embedded relay performs
//
// Request capture: every request that reaches the router lands in the
// request ring the app's Logs view reads — every HTTP method and every
// path (web UI, RPC bridge, registry listings, engine utility endpoints,
// generation calls — in flight first, so the Dashboard can pair them with
// the engine's active requests — and refused calls: 401, no-engine 503).
// The only exceptions are /health and the /logs/* endpoints themselves:
// the app polls both continuously and recording them would flush the
// bounded ring of real traffic.
//
// Lifecycle: the app writes routerstate (~/splashmanager/router.json) and
// spawns this binary detached. The router re-reads the state file every
// second (engine base, API key, port, extra addrs, Vite URL) and rebinds
// when the port changes. It exits when the engine is unreachable AND the
// app process that last wrote the state is gone — so closing the app with
// no engine closes the router, while closing it with a live engine keeps
// the API serving.
package routerd

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"splashmanager/routerstate"
)

// BuildID identifies the build this binary was compiled from (vcs
// revision, "+modified" for a dirty tree); "" when unavailable. The
// /health handler advertises it and the app compares it against its own
// build to replace a leftover daemon from an older build instead of
// adopting it forever — an adopted daemon would never pick up router
// fixes (it outlives the app while an engine runs).
func BuildID() string { return buildID() }

var buildID = sync.OnceValue(computeBuildID)

func computeBuildID() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var rev, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if rev == "" {
		return ""
	}
	if modified == "true" {
		return rev + "+modified"
	}
	return rev
}

// Run builds the daemon for the given state and DB paths and runs it until
// the exit rule fires or a signal arrives.
func Run(statePath, dbPath string) error {
	r := &Router{statePath: statePath, dbPath: dbPath}
	return r.Run()
}

// DefaultDBPath is the SQLite registry the router reads the model list
// from (read-only).
func DefaultDBPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "splashmanager", "splashmanager.db")
}

// Router is the running daemon.
type Router struct {
	statePath string
	dbPath    string

	mu      sync.Mutex
	st      routerstate.State
	servers []*http.Server
	bound   []string // the addresses currently bound

	devMu    sync.Mutex
	devOK    bool
	devSince time.Time

	engMu      sync.Mutex
	engFails   int
	engFailsAt time.Time

	// reqMu guards the API request ring the Logs view reads back.
	reqMu      sync.Mutex
	reqs       []apiRecord
	reqSeq     int64
	clearEpoch uint64 // bumped by every ring clear; completions started before it are dropped instead of re-appended (reqMu)
	bodyBytes  int64  // total stored body bytes across the ring (reqMu)
}

// Run loads the state, binds, and serves until the exit rule fires or a
// signal arrives.
func (r *Router) Run() error {
	st, err := routerstate.ReadFrom(r.statePath)
	if err != nil {
		return fmt.Errorf("read state %s: %w", r.statePath, err)
	}
	r.mu.Lock()
	r.st = st
	r.mu.Unlock()
	r.bind()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go r.watch()
	go r.exitWatch()
	<-stop
	r.shutdown()
	return nil
}

// shutdown closes the listeners.
func (r *Router) shutdown() {
	r.mu.Lock()
	servers := r.servers
	r.servers = nil
	r.mu.Unlock()
	for _, srv := range servers {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
}

// watch re-reads the state file every second and rebinds when the listen
// addresses change.
func (r *Router) watch() {
	var lastMod time.Time
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for range tick.C {
		info, err := os.Stat(r.statePath)
		if err != nil {
			continue
		}
		if !info.ModTime().After(lastMod) {
			continue
		}
		lastMod = info.ModTime()
		st, err := routerstate.ReadFrom(r.statePath)
		if err != nil {
			continue
		}
		r.mu.Lock()
		rebind := !sameAddrs(r.bound, addrsFor(st))
		r.st = st
		r.mu.Unlock()
		if rebind {
			r.shutdown()
			r.bind()
		}
	}
}

// exitWatch applies the lifecycle rule: when the engine is unreachable and
// the app that wrote the state is gone, the router exits. Engine
// unreachability is probed directly (the app may be dead, so the state
// file's engine flag is stale by definition).
func (r *Router) exitWatch() {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for range tick.C {
		r.mu.Lock()
		st := r.st
		r.mu.Unlock()
		if st.AppPID == 0 || !processAlive(st.AppPID) {
			// the app is gone: judge by the engine itself
			if r.engineUnreachable(st) {
				log.Println("router: app gone and engine unreachable — exiting")
				r.shutdown()
				os.Exit(0)
			}
			continue
		}
		// app alive: reset the failure streak when the engine answers
		r.engMu.Lock()
		r.engFails = 0
		r.engMu.Unlock()
	}
}

// engineUnreachable reports whether the engine has failed enough probes in
// a row to count as down (3 consecutive failures).
func (r *Router) engineUnreachable(st routerstate.State) bool {
	if st.EngineBase == "" {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, st.EngineBase+"/health", nil)
	resp, err := http.DefaultClient.Do(req)
	if err == nil {
		resp.Body.Close()
		if resp.StatusCode == 200 {
			r.engMu.Lock()
			r.engFails = 0
			r.engMu.Unlock()
			return false
		}
	}
	r.engMu.Lock()
	defer r.engMu.Unlock()
	if time.Since(r.engFailsAt) > 30*time.Second {
		r.engFails = 0 // a long gap restarts the streak
	}
	r.engFailsAt = time.Now()
	r.engFails++
	return r.engFails >= 3
}

func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

func addrsFor(st routerstate.State) []string {
	port := st.Port
	if port == 0 {
		port = 8080
	}
	out := []string{fmt.Sprintf("127.0.0.1:%d", port)}
	for _, ip := range st.Addrs {
		out = append(out, fmt.Sprintf("%s:%d", ip, port))
	}
	return out
}

func sameAddrs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// bind starts listeners on every state address.
func (r *Router) bind() {
	r.mu.Lock()
	st := r.st
	addrs := addrsFor(st)
	handler := r.recordAll(r.authed(r.mux()))
	r.mu.Unlock()

	r.mu.Lock()
	r.servers = nil
	r.bound = nil
	for _, addr := range addrs {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			log.Println("router listen", addr, ":", err)
			continue
		}
		srv := &http.Server{Addr: addr, Handler: handler}
		r.servers = append(r.servers, srv)
		r.bound = append(r.bound, addr)
		go func() {
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				log.Println("router serve:", err)
			}
		}()
		log.Println("router on", addr)
	}
	r.mu.Unlock()
}

// ---- HTTP surface ----

func (r *Router) mux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Splashrouter", "splashrouter")
		if id := BuildID(); id != "" {
			w.Header().Set("X-Splashrouter-Build", id)
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /ready", r.ready)
	mux.HandleFunc("GET /models", r.appModels)
	mux.HandleFunc("GET /v1/models", r.appModels)
	mux.HandleFunc("GET /logs/requests", r.listRequests)
	mux.HandleFunc("GET /logs/request", r.getRequest)
	mux.HandleFunc("POST /logs/requests/clear", r.clearRequests)
	// single catch-all: "GET /" would be a subtree pattern and swallow every
	// GET path, so the root dispatch lives inside the handler
	mux.HandleFunc("/", r.handle)
	return mux
}

// isAPIPath reports whether a path belongs to the engine's API surface
// (authed, proxied to the engine). Everything else is web: served by the
// Vite dev server when it runs, 404 otherwise — browsers cannot send
// Bearer headers, so web paths are never authed.
func isAPIPath(p string) bool {
	switch p {
	case "/health", "/ready", "/status", "/metrics", "/models", "/tokenize", "/apply-template":
		return true
	}
	return strings.HasPrefix(p, "/v1/")
}

// isBridgePath reports whether a path belongs to the web bridge the
// embedded relay serves (RPC calls, SSE events, auth status, the shim
// itself). The router proxies these to the relay — it enforces its own
// Bearer auth (the shim's login overlay handles the 401) — so the Vite
// page works in a regular browser, not only inside the app window.
func isBridgePath(p string) bool {
	switch p {
	case "/rpc", "/events", "/auth", "/shim.js":
		return true
	}
	return false
}

// requiresAuth reports whether a path is guarded by the Bearer check: the
// engine's API surface plus the request-log endpoints the app backend polls
// with the same key.
func requiresAuth(p string) bool {
	return p != "/health" && (isAPIPath(p) || strings.HasPrefix(p, "/logs/"))
}

// authed wraps the mux with the Bearer check for API paths only (key read
// live from the state, so a key change applies without a restart).
// /health and all web paths stay public. Errors use each path's dialect
// shape. Refusals are recorded by the recordAll wrapper further out —
// except /v1/* generation paths, which recordAll skips (proxyLogged owns
// them); those refusals never reach proxyLogged, so they are recorded here.
func (r *Router) authed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, rec *http.Request) {
		start := time.Now()
		epoch := r.currentEpoch()
		p := rec.URL.Path
		if requiresAuth(p) {
			r.mu.Lock()
			key := r.st.APIKey
			r.mu.Unlock()
			if key != "" && rec.Header.Get("Authorization") != "Bearer "+key {
				r.mu.Lock()
				capture := r.st.CaptureBodies
				r.mu.Unlock()
				sr := &statusRecorder{ResponseWriter: w, capture: capture}
				writeErr(sr, p, http.StatusUnauthorized, "invalid api key", "authentication_error")
				if strings.HasPrefix(p, "/v1/") && p != "/v1/models" {
					// recordAll skips /v1/* generation paths (proxyLogged
					// owns them) and this refusal never reaches proxyLogged,
					// so record it here
					r.recordFinished(start, rec, sr, epoch)
				}
				return
			}
		}
		next.ServeHTTP(w, rec)
	})
}

// recordAll is the single request-capture point: every request that reaches
// the router is recorded — every HTTP method, every path (web UI, RPC bridge,
// engine API surface, utility endpoints, refusals) — with method, path,
// status, duration, sizes, and, when body capture is on, full bodies.
//
// Excluded: /health and the /logs/* endpoints themselves. The app polls both
// continuously (health every ~10s, the Logs/Dashboard views every 3s); they
// are the router's own plumbing, and recording them would flush real
// traffic out of the ring within minutes.
func (r *Router) recordAll(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, rec *http.Request) {
		p := rec.URL.Path
		if p == "/health" || p == "/logs" || strings.HasPrefix(p, "/logs/") {
			next.ServeHTTP(w, rec)
			return
		}
		// /v1/* generation flows are recorded in-flight by proxyLogged
		// (begin/end pair) so the Dashboard can show them live; skip those
		// here to avoid double entries. GET /v1/models is not a generation
		// flow and is recorded by this wrapper.
		if strings.HasPrefix(p, "/v1/") && p != "/v1/models" {
			next.ServeHTTP(w, rec)
			return
		}
		start := time.Now()
		epoch := r.currentEpoch()
		r.mu.Lock()
		capture := r.st.CaptureBodies
		r.mu.Unlock()
		// /rpc is the app's own bridge plumbing: its payloads can be huge
		// (they carry binding results back to the UI) and storing them
		// would eat the whole body budget. Metadata only.
		if p == "/rpc" {
			capture = false
		}
		sr := &statusRecorder{ResponseWriter: w, capture: capture}
		next.ServeHTTP(sr, rec)
		r.recordFinished(start, rec, sr, epoch)
	})
}

func writeErr(w http.ResponseWriter, path string, code int, msg, errType string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	body := map[string]any{}
	if strings.HasPrefix(path, "/v1/messages") {
		body = map[string]any{
			"type":  "error",
			"error": map[string]string{"type": errType, "message": msg},
		}
	} else {
		body = map[string]any{
			"error": map[string]string{"message": msg, "type": "server_error", "code": "internal_error"},
		}
	}
	_ = json.NewEncoder(w).Encode(body)
}

// ready reflects the engine, not the router.
func (r *Router) ready(w http.ResponseWriter, rec *http.Request) {
	r.mu.Lock()
	base := r.st.EngineBase
	r.mu.Unlock()
	if base == "" {
		w.WriteHeader(503)
		_, _ = w.Write([]byte("no engine"))
		return
	}
	ctx, cancel := context.WithTimeout(rec.Context(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/ready", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		if resp != nil {
			resp.Body.Close()
		}
		w.WriteHeader(503)
		_, _ = w.Write([]byte("engine not ready"))
		return
	}
	resp.Body.Close()
	w.WriteHeader(200)
	_, _ = w.Write([]byte("ready"))
}

// handle is the catch-all: bridge paths go to the embedded relay, API
// paths stream to the engine (generation bodies get the model's profile
// injected); every other path is web — proxied to the Vite dev server when
// it runs (whole site: pages, assets, HMR, with the browser shim injected
// into HTML), else to the relay's built UI (production). With no engine the
// API answers the same 503 model_not_served the embedded relay uses.
func (r *Router) handle(w http.ResponseWriter, rec *http.Request) {
	start := time.Now()
	epoch := r.currentEpoch()
	p := rec.URL.Path
	if isBridgePath(p) {
		proxyTo(r.relayBase(), "relay unavailable")(w, rec)
		return
	}
	if !isAPIPath(p) {
		r.mu.Lock()
		dev := r.st.DevURL
		r.mu.Unlock()
		if dev != "" && r.devReachable() {
			proxyDev(dev)(w, rec)
			return
		}
		// No dev server: the relay serves the built UI (production).
		proxyTo(r.relayBase(), "relay unavailable")(w, rec)
		return
	}
	r.mu.Lock()
	st := r.st
	r.mu.Unlock()
	if st.EngineBase == "" {
		w.Header().Set("Retry-After", "5")
		// /v1/* flows are owned by proxyLogged's in-flight pair, which this
		// guard bypasses, and the recordAll wrapper skips them — record the
		// refusal here (/v1/models is recorded by the wrapper as usual)
		if strings.HasPrefix(p, "/v1/") && p != "/v1/models" {
			sr := &statusRecorder{ResponseWriter: w, capture: st.CaptureBodies}
			writeErr(sr, p, 503, "model_not_served: no engine", "server_error")
			r.recordFinished(start, rec, sr, epoch)
			return
		}
		writeErr(w, p, 503, "model_not_served: no engine", "server_error")
		return
	}
	if strings.HasPrefix(p, "/v1/") {
		r.proxyLogged(w, rec, st)
		return
	}
	// engine utility endpoints (/status, /metrics, /tokenize,
	// /apply-template, …): stream through as before; the recordAll wrapper
	// logs the finished request
	proxyTo(st.EngineBase, "model_not_served: engine unreachable")(w, rec)
}

// respBodyCap is the sanity cap for ONE captured response body. Real
// responses fit whole; only pathological streams (runaway engines, binary
// dumps) stop here, and the stored body carries a visible truncation
// marker. Bodies are otherwise kept complete — the modal scrolls.
// var so tests can shrink it.
var respBodyCap = 64 << 20

// truncMark is appended when a response body hits respBodyCap.
const truncMark = "\n…[body truncated]"

// bodyBudget bounds the TOTAL body bytes kept across the ring. When a new
// body would not fit, the oldest stored bodies are evicted first, so the
// request being recorded always keeps its bodies. var so tests can shrink
// it.
var bodyBudget int64 = 256 << 20

// reqRingCap bounds the in-memory request ring the Logs view reads back.
// Generous because every path is recorded now (web UI, RPC bridge, API),
// not just the API surface.
const reqRingCap = 2000

// apiRecord is one captured API request in the ring.
type apiRecord struct {
	Seq      int64  `json:"seq"`
	At       int64  `json:"at"` // unix milliseconds when the request arrived
	Method   string `json:"method"`
	Path     string `json:"path"`
	Model    string `json:"model"`  // the id the client asked for
	Status   int    `json:"status"` // 0 while in flight (record exists before the proxy runs)
	DurMS    int64  `json:"dur_ms"`
	ReqBytes int64  `json:"req_bytes"`
	ResBytes int64  `json:"res_bytes"`
	Effort     string `json:"effort,omitempty"`     // reasoning effort the engine received; "" = not reasoning
	ReqBody    string `json:"req_body,omitempty"`   // kept whole, opt-in
	ResBody    string `json:"res_body,omitempty"`   // kept whole, opt-in
	ReqHeaders string `json:"req_headers,omitempty"` // "Key: value" dump, opt-in
	ResHeaders string `json:"res_headers,omitempty"` // "Key: value" dump, opt-in
}

// headerText renders headers as sorted "Key: value" lines (the same shape
// http.Header.Write produces) for the request-detail modal.
func headerText(h http.Header) string {
	if len(h) == 0 {
		return ""
	}
	var b strings.Builder
	_ = h.Write(&b)
	return strings.TrimSuffix(b.String(), "\r\n")
}

// freeBodyBytes evicts stored bodies oldest-first until need bytes fit
// under the global budget. Callers hold reqMu. The newest records are
// spared: old records degrade to metadata-only under pressure.
func (r *Router) freeBodyBytes(need int) {
	for i := range r.reqs {
		if r.bodyBytes+int64(need) <= bodyBudget {
			return
		}
		o := &r.reqs[i]
		n := int64(len(o.ReqBody)) + int64(len(o.ResBody))
		if n > 0 {
			o.ReqBody, o.ResBody = "", ""
			r.bodyBytes -= n
		}
	}
}

// addRequest appends one completed record, keeping the ring bounded.
func (r *Router) addRequest(rec apiRecord) {
	r.appendRequest(rec)
}

// beginRequest appends an in-flight record (Status 0) BEFORE the proxy
// runs, so consumers (the Dashboard live rows) can pair it with the
// engine's active request; endRequest fills in the outcome. Returns
// the seq endRequest updates.
func (r *Router) beginRequest(rec apiRecord) int64 {
	return r.appendRequest(rec)
}

func (r *Router) appendRequest(rec apiRecord) int64 {
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	return r.appendLocked(rec)
}

// appendLocked appends rec to the ring. Callers hold reqMu.
func (r *Router) appendLocked(rec apiRecord) int64 {
	r.reqSeq++
	rec.Seq = r.reqSeq
	r.freeBodyBytes(len(rec.ReqBody) + len(rec.ResBody))
	r.reqs = append(r.reqs, rec)
	if over := len(r.reqs) - reqRingCap; over > 0 {
		for _, o := range r.reqs[:over] {
			r.bodyBytes -= int64(len(o.ReqBody)) + int64(len(o.ResBody))
		}
		r.reqs = r.reqs[over:]
	}
	r.bodyBytes += int64(len(rec.ReqBody)) + int64(len(rec.ResBody))
	return rec.Seq
}

// currentEpoch returns the ring's clear epoch: a request that started in
// an older epoch must not re-enter the ring when it finishes after a
// clear (recordFinished checks via addRequestIfEpoch).
func (r *Router) currentEpoch() uint64 {
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	return r.clearEpoch
}

// addRequestIfEpoch appends rec only when no clear happened since epoch
// was captured; reports whether the record was kept.
func (r *Router) addRequestIfEpoch(rec apiRecord, epoch uint64) bool {
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	if epoch != r.clearEpoch {
		return false
	}
	r.appendLocked(rec)
	return true
}

func (r *Router) endRequest(seq int64, status int, durMS, resBytes int64, resBody, resHeaders string) {
	r.reqMu.Lock()
	defer r.reqMu.Unlock()
	r.freeBodyBytes(len(resBody))
	for i := range r.reqs {
		if r.reqs[i].Seq == seq {
			r.reqs[i].Status = status
			r.reqs[i].DurMS = durMS
			r.reqs[i].ResBytes = resBytes
			r.reqs[i].ResBody = resBody
			r.reqs[i].ResHeaders = resHeaders
			r.bodyBytes += int64(len(resBody))
			return
		}
	}
}

// recordFinished logs one completed request that never had an in-flight
// phase (registry listings, engine utility endpoints, auth failures): the
// Dashboard pairs in-flight records with the engine's active requests, and
// only generation requests are those. The response body is kept only when
// the recorder captured it (CaptureBodies on). A completion whose epoch
// predates a ring clear is dropped, not re-appended.
func (r *Router) recordFinished(start time.Time, rec *http.Request, sr *statusRecorder, epoch uint64) {
	reqBytes := int64(0)
	if rec.ContentLength > 0 {
		reqBytes = rec.ContentLength
	}
	reqHeaders := ""
	if sr.capture {
		reqHeaders = headerText(rec.Header)
	}
	r.addRequestIfEpoch(apiRecord{
		At:         start.UnixMilli(),
		Method:     rec.Method,
		Path:       rec.URL.Path,
		Status:     sr.status,
		DurMS:      time.Since(start).Milliseconds(),
		ReqBytes:   reqBytes,
		ResBytes:   sr.bytes,
		ResBody:    string(sr.buf),
		ReqHeaders: reqHeaders,
		ResHeaders: sr.hdrs,
	}, epoch)
}

// statusRecorder captures the response status, byte count, and — when
// capture is on — a snapshot of the response headers and the full body
// (up to respBodyCap). It forwards Flush and unwraps so SSE streaming and
// http.ResponseController keep working through it.
type statusRecorder struct {
	http.ResponseWriter
	status    int
	bytes     int64
	buf       []byte
	hdrs      string
	capture   bool
	truncated bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	if sr.status == 0 {
		sr.status = code
		if sr.capture {
			sr.hdrs = headerText(sr.ResponseWriter.Header())
		}
	}
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	if sr.status == 0 {
		sr.status = http.StatusOK
		if sr.capture {
			// implicit 200: headers are final by the first Write
			sr.hdrs = headerText(sr.ResponseWriter.Header())
		}
	}
	if sr.capture && len(sr.buf) < respBodyCap {
		room := respBodyCap - len(sr.buf)
		if len(b) > room {
			sr.buf = append(sr.buf, b[:room]...)
			if !sr.truncated {
				sr.truncated = true
				keep := respBodyCap - len(truncMark)
				sr.buf = append(sr.buf[:keep], truncMark...)
			}
		} else {
			sr.buf = append(sr.buf, b...)
		}
	}
	n, err := sr.ResponseWriter.Write(b)
	sr.bytes += int64(n)
	return n, err
}

func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter { return sr.ResponseWriter }

// proxyLogged streams a /v1/* request to the engine while recording it in
// the request ring: the model the client asked for (applyProfile rewrites
// the body), the response status and timing, byte counts, and — when the
// app enabled it — full request/response bodies.
func (r *Router) proxyLogged(w http.ResponseWriter, rec *http.Request, st routerstate.State) {
	p := rec.URL.Path
	model, effort, reqBody := "", "", []byte(nil)
	if rec.Method == http.MethodPost && genPaths[p] &&
		strings.Contains(rec.Header.Get("Content-Type"), "json") {
		model, reqBody, effort = r.applyProfile(rec, st)
	}
	// bodies (both sides) are opt-in: the request body is only kept when
	// the app enabled capture, like the response stream below
	reqLog := []byte(nil)
	reqHeaders := ""
	if st.CaptureBodies {
		reqLog = reqBody
		reqHeaders = headerText(rec.Header)
	}
	// non-generation POSTs never read their body for a profile — fall back
	// to ContentLength so their recorded size is not a bogus zero
	reqBytes := int64(len(reqBody))
	if reqBytes == 0 && rec.ContentLength > 0 {
		reqBytes = rec.ContentLength
	}
	start := time.Now()
	sr := &statusRecorder{ResponseWriter: w, capture: st.CaptureBodies}
	// in-flight record first (Status 0): the Dashboard pairs it with
	// the engine's active request to show the reasoning effort live.
	// It opens BEFORE the load wait below so a model_not_served refusal
	// lands in the ring too — every request is logged, refusals included.
	seq := r.beginRequest(apiRecord{
		At:         start.UnixMilli(),
		Method:     rec.Method,
		Path:       p,
		Model:      model,
		Effort:     effort,
		ReqBytes:   reqBytes,
		ReqBody:    string(reqLog),
		ReqHeaders: reqHeaders,
	})
	ended := false
	finish := func() {
		if ended {
			return
		}
		ended = true
		status := sr.status
		if status == 0 {
			status = http.StatusBadGateway
		}
		r.endRequest(seq, status, time.Since(start).Milliseconds(), sr.bytes, string(sr.buf), sr.hdrs)
	}
	// a panic in the proxy must not strand the record at ⏰ forever
	defer finish()

	// load-on-demand: a generation request for a registered but unloaded
	// model waits for the app to load it, like the embedded relay does.
	if model != "" {
		if reason, retry := r.awaitModel(rec, model); reason != "" {
			if retry {
				sr.Header().Set("Retry-After", "10")
			}
			writeErr(sr, p, 503, "model_not_served: "+reason, "server_error")
			finish()
			return
		}
	}
	proxyTo(st.EngineBase, "model_not_served: engine unreachable")(sr, rec)
	finish()
}

// loadWait bounds how long a generation request holds on a model that is
// still loading, mirroring the embedded relay.
const loadWait = 15 * time.Minute

// autoLoadResult mirrors the app's API.AutoLoad answer.
type autoLoadResult struct {
	Served bool   `json:"served"`
	Retry  bool   `json:"retry"`
	Reason string `json:"reason"`
}

// awaitModel holds a generation request while its model loads, mirroring
// the embedded relay's load-on-demand: it asks the app through the relay's
// RPC bridge (loopback, Bearer-authed like every bridge call), which
// triggers the load and reports whether the request can be proxied yet.
// When the app is unreachable (quit with a live engine) the request falls
// through to the engine's own answer.
func (r *Router) awaitModel(rec *http.Request, modelID string) (string, bool) {
	r.mu.Lock()
	key := r.st.APIKey
	uiPort := r.st.UIPort
	r.mu.Unlock()
	if uiPort == 0 {
		uiPort = 8090
	}
	deadline := time.Now().Add(loadWait)
	for {
		served, retry, reason, err := autoLoadRPC(rec.Context(), key, uiPort, modelID)
		if err != nil {
			return "", false // app unreachable: the engine answers as before
		}
		if served || !retry || time.Now().After(deadline) || rec.Context().Err() != nil {
			return reason, retry
		}
		select {
		case <-rec.Context().Done():
			return reason, retry
		case <-time.After(time.Second):
		}
	}
}

// autoLoadRPC makes one API.AutoLoad call against the relay's RPC bridge.
func autoLoadRPC(ctx context.Context, key string, uiPort int, modelID string) (bool, bool, string, error) {
	body, err := json.Marshal(map[string]any{
		"method": "API.AutoLoad",
		"args":   []any{modelID},
	})
	if err != nil {
		return false, false, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("http://127.0.0.1:%d/rpc", uiPort), strings.NewReader(string(body)))
	if err != nil {
		return false, false, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return false, false, "", err
	}
	defer resp.Body.Close()
	var envelope struct {
		OK    bool           `json:"ok"`
		Value autoLoadResult `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return false, false, "", err
	}
	if !envelope.OK {
		return false, false, "", fmt.Errorf("rpc call failed")
	}
	return envelope.Value.Served, envelope.Value.Retry, envelope.Value.Reason, nil
}

// listRequests returns the ring WITHOUT bodies or headers: the app polls
// this every few seconds, and with full bodies kept it grew to hundreds
// of MB per poll (its payload travelled back over the /rpc bridge, whose
// recorded responses then ate the body budget — a feedback loop). The
// detail modal fetches one record via getRequest instead.
func (r *Router) listRequests(w http.ResponseWriter, _ *http.Request) {
	r.reqMu.Lock()
	out := make([]apiRecord, len(r.reqs))
	for i, rec := range r.reqs {
		rec.ReqBody, rec.ResBody = "", ""
		rec.ReqHeaders, rec.ResHeaders = "", ""
		out[i] = rec
	}
	r.reqMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// getRequest returns one full record (bodies and headers included) by
// seq — the payload the detail modal shows.
func (r *Router) getRequest(w http.ResponseWriter, rec *http.Request) {
	seq, err := strconv.ParseInt(rec.URL.Query().Get("seq"), 10, 64)
	if err != nil {
		writeErr(w, "/logs/request", http.StatusBadRequest, "seq query parameter required", "invalid_request_error")
		return
	}
	r.reqMu.Lock()
	for i := range r.reqs {
		if r.reqs[i].Seq == seq {
			out := r.reqs[i]
			r.reqMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out)
			return
		}
	}
	r.reqMu.Unlock()
	writeErr(w, "/logs/request", http.StatusNotFound, "no such request", "invalid_request_error")
}

// clearRequests empties the ring (the Logs view's Clear button). The
// epoch bump bars requests that started before the clear from
// re-appending their records when they finish (see currentEpoch).
func (r *Router) clearRequests(w http.ResponseWriter, _ *http.Request) {
	r.reqMu.Lock()
	r.reqs = nil
	r.bodyBytes = 0
	r.clearEpoch++
	r.reqMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// devReachable probes the Vite URL, caching the result for 2 s.
func (r *Router) devReachable() bool {
	r.mu.Lock()
	dev := r.st.DevURL
	r.mu.Unlock()
	if dev == "" {
		return false
	}
	parsed, err := url.Parse(dev)
	if err != nil || parsed.Host == "" {
		return false
	}
	r.devMu.Lock()
	if time.Since(r.devSince) < 2*time.Second {
		ok := r.devOK
		r.devMu.Unlock()
		return ok
	}
	r.devMu.Unlock()
	conn, err := net.DialTimeout("tcp", parsed.Host, 300*time.Millisecond)
	ok := err == nil
	if ok {
		conn.Close()
	}
	r.devMu.Lock()
	r.devOK, r.devSince = ok, time.Now()
	r.devMu.Unlock()
	return ok
}

// relayBase returns the embedded relay's loopback URL: the bridge target and
// the web fallback for when no Vite dev server runs (the relay serves the
// built frontend in production).
func (r *Router) relayBase() string {
	r.mu.Lock()
	uiPort := r.st.UIPort
	r.mu.Unlock()
	if uiPort == 0 {
		uiPort = 8090
	}
	return fmt.Sprintf("http://127.0.0.1:%d", uiPort)
}

// generation paths whose JSON bodies get the model's profile injected.
var genPaths = map[string]bool{
	"/v1/chat/completions": true,
	"/v1/completions":      true,
	"/v1/messages":         true,
}

// fields the Anthropic dialect accepts (everything else in a profile is
// OpenAI-only and skipped for /v1/messages).
var anthropicFields = map[string]bool{"temperature": true, "top_p": true, "top_k": true}

// proxyTo builds a streaming reverse proxy for one target base URL. errMsg
// shapes the 503 when the target is unreachable.
func proxyTo(base, errMsg string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, rec *http.Request) {
		target, err := url.Parse(base)
		if err != nil {
			writeErr(w, rec.URL.Path, 503, errMsg, "server_error")
			return
		}
		proxy := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(target)
				pr.Out.Host = target.Host
			},
			FlushInterval: 50 * time.Millisecond, // stream SSE chunks promptly
			ErrorHandler: func(w http.ResponseWriter, rec *http.Request, err error) {
				w.Header().Set("Retry-After", "5")
				writeErr(w, rec.URL.Path, 503, errMsg, "server_error")
			},
		}
		proxy.ServeHTTP(w, rec)
	}
}

// proxyDev proxies the web to the Vite dev server and injects the browser
// bridge shim into HTML responses, so the page works in a regular browser
// (inside the app window the host already provides globalThis.mygo and the
// shim is a no-op).
func proxyDev(base string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, rec *http.Request) {
		target, err := url.Parse(base)
		if err != nil {
			http.NotFound(w, rec)
			return
		}
		proxy := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(target)
				pr.Out.Host = target.Host
			},
			FlushInterval:  50 * time.Millisecond,
			ModifyResponse: injectShim,
			ErrorHandler:   func(w http.ResponseWriter, rec *http.Request, err error) { http.NotFound(w, rec) },
		}
		proxy.ServeHTTP(w, rec)
	}
}

// injectShim rewrites HTML responses to load the browser bridge before the
// app bundle: a classic script runs before the deferred module scripts, so
// globalThis.mygo is installed by the time the app calls it.
func injectShim(resp *http.Response) error {
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return err
	}
	html := string(body)
	if !strings.Contains(html, "/shim.js") {
		html = strings.Replace(html, "</head>", `<script src="/shim.js"></script></head>`, 1)
	}
	resp.Body = io.NopCloser(strings.NewReader(html))
	resp.ContentLength = int64(len(html))
	resp.Header.Set("Content-Length", strconv.Itoa(len(html)))
	return nil
}

// requestEffort resolves the reasoning effort the engine will apply
// for a generation body AFTER profile injection, across dialects:
// chat_template_kwargs outranks the dialect fields (enable_thinking
// false turns thinking off outright); "none" also means off. Returns
// "" when the request does not reason, "on" when thinking is enabled
// without a named level (Anthropic thinking, enable_thinking true).
func requestEffort(obj map[string]any) string {
	kwargs, _ := obj["chat_template_kwargs"].(map[string]any)
	if b, ok := kwargs["enable_thinking"].(bool); ok && !b {
		return ""
	}
	clean := func(v any) (string, bool) {
		s, ok := v.(string)
		if !ok {
			return "", false
		}
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "none" {
			return "", true // present but off
		}
		for _, c := range s {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return "", false
			}
		}
		return s, s != ""
	}
	effortOf := func(m map[string]any, key string) (string, bool) {
		if m == nil {
			return "", false
		}
		return clean(m[key])
	}
	if e, ok := effortOf(kwargs, "reasoning_effort"); ok {
		return e
	} else if _, present := kwargs["reasoning_effort"]; present {
		return "" // kwargs effort "none" (or unusable): off
	}
	if e, ok := effortOf(obj, "reasoning_effort"); ok {
		return e
	} else if _, present := obj["reasoning_effort"]; present {
		return ""
	}
	if reasoning, _ := obj["reasoning"].(map[string]any); reasoning != nil {
		if e, ok := effortOf(reasoning, "effort"); ok {
			return e
		}
	}
	if oc, _ := obj["output_config"].(map[string]any); oc != nil {
		if e, ok := effortOf(oc, "effort"); ok {
			return e
		}
	}
	if b, ok := kwargs["enable_thinking"].(bool); ok && b {
		return "on"
	}
	if th, _ := obj["thinking"].(map[string]any); th != nil {
		if t, _ := th["type"].(string); t == "enabled" || t == "adaptive" {
			return "on"
		}
	}
	return ""
}

// applyProfile rewrites the bare registry model id to the engine's id and
// injects the model's profile fields the client omitted. Any error, or
// nothing to change, leaves the request untouched. It returns the model id
// the client asked for ("" when the body was not parseable JSON), the
// original body bytes for the request log, and the reasoning effort the
// engine will apply (post-injection; "" = not reasoning).
func (r *Router) applyProfile(rec *http.Request, st routerstate.State) (string, []byte, string) {
	body, err := io.ReadAll(io.LimitReader(rec.Body, 32<<20))
	closeErr := rec.Body.Close()
	if err != nil || closeErr != nil {
		rec.Body = io.NopCloser(strings.NewReader(string(body)))
		return "", body, ""
	}
	restore := func() { rec.Body = io.NopCloser(strings.NewReader(string(body))) }

	var obj map[string]any
	if json.Unmarshal(body, &obj) != nil || obj == nil {
		restore()
		return "", body, ""
	}
	modelID, _ := obj["model"].(string)
	rewrote := false
	if modelID != "" && modelID == st.LoadedModel && st.EngineID != "" {
		obj["model"] = st.EngineID
		rewrote = true
	} else if modelID != "" && !strings.HasPrefix(modelID, "local/") {
		obj["model"] = "local/" + modelID
		rewrote = true
	}
	injected := []string{}
	if prof := r.profileFor(modelID); len(prof) > 0 {
		anthropic := strings.HasPrefix(rec.URL.Path, "/v1/messages")
		for k, v := range prof {
			if v == nil || v == "" {
				continue
			}
			if anthropic && !anthropicFields[k] {
				continue
			}
			if _, exists := obj[k]; exists {
				continue
			}
			obj[k] = v
			injected = append(injected, k)
		}
	}
	if !rewrote && len(injected) == 0 {
		restore()
		return modelID, body, requestEffort(obj)
	}
	newBody, err := json.Marshal(obj)
	if err != nil {
		restore()
		return modelID, body, requestEffort(obj)
	}
	rec.Body = io.NopCloser(strings.NewReader(string(newBody)))
	rec.ContentLength = int64(len(newBody))
	rec.Header.Set("Content-Length", strconv.Itoa(len(newBody)))
	return modelID, body, requestEffort(obj)
}

// ---- read-only SQLite registry ----

type modelRow struct {
	ID     string
	Family string
	Quant  string
	Path   string
	Served bool
	Format string
}

// appModels lists the registry in a shape that answers both dialects on
// the same path (each client ignores the other's fields). Drafts and
// auxiliary weights are omitted, as in the embedded relay.
func (r *Router) appModels(w http.ResponseWriter, rec *http.Request) {
	rows, err := r.queryModels()
	if err != nil {
		writeErr(w, "/models", 503, "registry unavailable: "+err.Error(), "server_error")
		return
	}
	now := time.Now().Unix()
	data := make([]map[string]any, 0, len(rows))
	for _, m := range rows {
		s := strings.ToLower(m.ID + " " + m.Path)
		if strings.Contains(s, "dflash2") || strings.Contains(s, "draft") {
			continue
		}
		family := strings.ToLower(m.Family)
		if strings.Contains(family, "tokenizer") || strings.Contains(family, "audioencoder") {
			continue
		}
		data = append(data, map[string]any{
			"id": m.ID, "object": "model", "created": now, "owned_by": "splashmanager",
			"type": "model", "display_name": m.ID, "created_at": time.Unix(now, 0).UTC().Format(time.RFC3339),
			"served": m.Served, "family": m.Family, "quant": m.Quant, "format": m.Format,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
}

func (r *Router) openRO() (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+r.dbPath+"?mode=ro")
	if err != nil {
		return nil, err
	}
	return db, nil
}

func (r *Router) queryModels() ([]modelRow, error) {
	db, err := r.openRO()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query("select id, family, quant, path, served, format from models order by id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []modelRow
	for rows.Next() {
		var m modelRow
		var served int
		if err := rows.Scan(&m.ID, &m.Family, &m.Quant, &m.Path, &served, &m.Format); err != nil {
			return nil, err
		}
		m.Served = served != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

// profileFor resolves the generation profile a model uses (assignment, else
// default, else none — the "__none" sentinel wins) and returns its fields.
func (r *Router) profileFor(modelID string) map[string]any {
	db, err := r.openRO()
	if err != nil {
		return nil
	}
	defer db.Close()
	setting := func(key string) string {
		var v string
		_ = db.QueryRow("select value from meta where key = ?", key).Scan(&v)
		return v
	}
	pid := ""
	if modelID != "" {
		var assigns map[string]string
		if raw := setting("model_profiles"); raw != "" {
			_ = json.Unmarshal([]byte(raw), &assigns)
		}
		pid = assigns[modelID]
		if pid == "__none" {
			return nil
		}
	}
	if pid == "" {
		pid = setting("default_profile")
	}
	if pid == "" {
		return nil
	}
	var raw string
	if err := db.QueryRow("select fields from profiles where id = ?", pid).Scan(&raw); err != nil || raw == "" {
		return nil
	}
	var fields map[string]any
	_ = json.Unmarshal([]byte(raw), &fields)
	return fields
}
