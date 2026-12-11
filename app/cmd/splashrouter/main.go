// Command splashrouter is the standalone API router: a small background
// daemon decoupled from the SplashManager app. It owns the API port
// (setting api_port) and survives app quit while an engine is active.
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
//	everything else   → streamed to the managed engine (OpenAI + Anthropic
//	                    dialects), with the model-id rewrite and profile
//	                    injection the embedded relay performs
//
// Lifecycle: the app writes routerstate (~/splashmanager/router.json) and
// spawns this binary detached. The router re-reads the state file every
// second (engine base, API key, port, extra addrs, Vite URL) and rebinds
// when the port changes. It exits when the engine is unreachable AND the
// app process that last wrote the state is gone — so closing the app with
// no engine closes the router, while closing it with a live engine keeps
// the API serving.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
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
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"splashmanager/routerstate"
)

func main() {
	statePath := flag.String("state", routerstate.Path(), "router state file")
	dbPath := flag.String("db", defaultDBPath(), "SQLite registry (read-only)")
	flag.Parse()

	r := &Router{statePath: *statePath, dbPath: *dbPath}
	if err := r.Run(); err != nil {
		log.Fatal(err)
	}
}

func defaultDBPath() string {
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
	handler := r.authed(r.mux())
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
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /ready", r.ready)
	mux.HandleFunc("GET /models", r.appModels)
	mux.HandleFunc("GET /v1/models", r.appModels)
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

// authed wraps the mux with the Bearer check for API paths only (key read
// live from the state, so a key change applies without a restart).
// /health and all web paths stay public. Errors use each path's dialect
// shape.
func (r *Router) authed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, rec *http.Request) {
		p := rec.URL.Path
		if p != "/health" && isAPIPath(p) {
			r.mu.Lock()
			key := r.st.APIKey
			r.mu.Unlock()
			if key != "" && rec.Header.Get("Authorization") != "Bearer "+key {
				writeErr(w, p, http.StatusUnauthorized, "invalid api key", "authentication_error")
				return
			}
		}
		next.ServeHTTP(w, rec)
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
		writeErr(w, p, 503, "model_not_served: no engine", "server_error")
		return
	}
	if rec.Method == http.MethodPost && genPaths[p] &&
		strings.Contains(rec.Header.Get("Content-Type"), "json") {
		r.applyProfile(rec, st)
	}
	proxyTo(st.EngineBase, "model_not_served: engine unreachable")(w, rec)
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

// applyProfile rewrites the bare registry model id to the engine's id and
// injects the model's profile fields the client omitted. Any error, or
// nothing to change, leaves the request untouched.
func (r *Router) applyProfile(rec *http.Request, st routerstate.State) {
	body, err := io.ReadAll(io.LimitReader(rec.Body, 32<<20))
	closeErr := rec.Body.Close()
	if err != nil || closeErr != nil {
		rec.Body = io.NopCloser(strings.NewReader(string(body)))
		return
	}
	restore := func() { rec.Body = io.NopCloser(strings.NewReader(string(body))) }

	var obj map[string]any
	if json.Unmarshal(body, &obj) != nil || obj == nil {
		restore()
		return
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
		return
	}
	newBody, err := json.Marshal(obj)
	if err != nil {
		restore()
		return
	}
	rec.Body = io.NopCloser(strings.NewReader(string(newBody)))
	rec.ContentLength = int64(len(newBody))
	rec.Header.Set("Content-Length", strconv.Itoa(len(newBody)))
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
func (r *Router) appModels(w http.ResponseWriter, _ *http.Request) {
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
