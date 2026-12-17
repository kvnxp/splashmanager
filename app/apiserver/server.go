// Package apiserver is the embedded HTTP server that runs from app start:
// OpenAI- and Anthropic-compatible endpoints relaying to the managed Splash
// server, plus /models and /v1/models (both dialects) from the app's SQLite
// registry. Auth: Bearer key from settings; empty key = auth off (Splash's
// behavior).
package apiserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"splashmanager/store"
)

// Config is the server's configuration read from the store.
type Config struct {
	Port   int
	APIKey string
	Bind   string   // listen host, default 127.0.0.1 (kept for reference)
	Addrs  []string // extra listen addresses (added interfaces' IPs)
}

// Server is the embedded relay.
type Server struct {
	st            *store.Store
	implURL       func() string                                    // current Splash base URL
	logs          func(source, line string)                        // request log sink, optional
	autoLoad      func(modelID string) (reason string, retry bool) // load-on-demand
	engineModelID func(appID string) string                        // the managed engine's own id for a loaded model (mlx-serve); "" = splash namespace
	rpc           *RPC                                             // bridge calls for the web UI
	hub           *Hub                                             // web UI event fan-out

	mu       sync.Mutex
	srv      *http.Server
	servers  []*http.Server
	port     int
	listenOn int // actual port bound (== port unless 0/failed)
}

// SetLogSink registers the request-log sink.
func (s *Server) SetLogSink(fn func(source, line string)) { s.logs = fn }

// SetAutoLoad registers the load-on-demand hook (splash.Service.AutoLoad).
func (s *Server) SetAutoLoad(fn func(modelID string) (string, bool)) { s.autoLoad = fn }

// SetEngineModelID registers the app-id → engine-id hook: when the managed
// engine is mlx-serve and a model is loaded, generation requests must name
// it by the engine's own id (the loaded path's basename), not Splash's
// local/<id> namespace.
func (s *Server) SetEngineModelID(fn func(appID string) string) { s.engineModelID = fn }

// New builds the relay. implURL returns the live Splash base URL.
func New(st *store.Store, implURL func() string) *Server {
	return &Server{st: st, implURL: implURL, rpc: NewRPC(), hub: NewHub()}
}

// RPC exposes the call dispatcher (main registers the bound API on it).
func (s *Server) RPC() *RPC { return s.rpc }

// Publish fans an event to web-UI clients (splashState, logLine, ...).
func (s *Server) Publish(name string, payload any) { s.hub.Publish(name, payload) }

// Config reads the settings table. The relay serves the web UI, the RPC
// bridge and the load-on-demand proxy on ui_port (default 8090); the
// public API port (api_port) belongs to the standalone splashrouter.
func (s *Server) Config() Config {
	portS, _ := s.st.GetSetting("ui_port")
	port := 8090
	fmt.Sscanf(portS, "%d", &port)
	key, _ := s.st.GetSetting("api_key")
	// api_key_disabled = "1" means auth is off even though a key is stored.
	disabled, _ := s.st.GetSetting("api_key_disabled")
	if disabled == "1" {
		key = ""
	}
	bind, _ := s.st.GetSetting("api_bind")
	if bind == "" {
		bind = "127.0.0.1"
	}
	return Config{Port: port, APIKey: key, Bind: bind, Addrs: s.extraAddrs()}
}

// extraAddrs returns the added interfaces' IPs (setting api_interfaces JSON).
func (s *Server) extraAddrs() []string {
	raw, _ := s.st.GetSetting("api_interfaces")
	var out []string
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	return out
}

// Start launches listeners: 127.0.0.1 always, plus every added interface IP.
// Restart to apply changes.
func (s *Server) Start(cfg Config) error {
	s.Stop()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /ready", s.ready)
	mux.HandleFunc("GET /models", s.appModels)
	mux.HandleFunc("GET /v1/models", s.appModels)
	mux.HandleFunc("POST /rpc", s.rpcCall)
	mux.HandleFunc("/", s.proxy)
	authedMux := s.authed(mux, cfg.APIKey)

	// Outer mux: the web-UI shell is public (no secrets in the page); all
	// data paths (/rpc, /events, /v1, proxy) stay behind the key.
	outer := http.NewServeMux()
	outer.HandleFunc("GET /auth", s.authStatus)
	outer.HandleFunc("GET /events", s.events)
	outer.HandleFunc("GET /shim.js", webStatic)
	outer.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		s.webRoot(w, r, authedMux)
	})
	if assets, err := uiAssets(); err == nil {
		// FileServerFS doesn't know the mux prefix — strip it first.
		outer.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(assets)))
	}
	outer.Handle("/", authedMux)

	addrs := append([]string{fmt.Sprintf("127.0.0.1:%d", cfg.Port)},
		mapSlice(cfg.Addrs, func(ip string) string { return fmt.Sprintf("%s:%d", ip, cfg.Port) })...)

	s.mu.Lock()
	s.srv = nil
	s.servers = nil
	s.port = cfg.Port
	for _, addr := range addrs {
		srv := &http.Server{Addr: addr, Handler: outer}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			log.Println("api server listen", addr, ":", err)
			continue
		}
		s.servers = append(s.servers, srv)
		go func() {
			if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
				log.Println("api server:", err)
			}
		}()
		log.Println("api server on", addr)
	}
	n := len(s.servers)
	s.mu.Unlock()
	if n == 0 {
		return fmt.Errorf("api server: no address could be bound")
	}
	return nil
}

func mapSlice[T, R any](in []T, fn func(T) R) []R {
	out := make([]R, 0, len(in))
	for _, v := range in {
		out = append(out, fn(v))
	}
	return out
}

// Stop shuts the relay down.
func (s *Server) Stop() {
	s.mu.Lock()
	servers := s.servers
	s.servers = nil
	s.srv = nil
	s.mu.Unlock()
	for _, srv := range servers {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
}

// authed wraps the mux with Bearer auth when a key is set. Errors use each
// path's dialect shape (OpenAI {"error":{message,type,code}}, Anthropic
// {"type":"error","error":{type,message}}).
func (s *Server) authed(next http.Handler, key string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
			writeErr(w, r, http.StatusUnauthorized, "invalid api key", "authentication_error")
			if s.logs != nil {
				s.logs("api", fmt.Sprintf("%s %s → 401", r.Method, r.URL.Path))
			}
			return
		}
		next.ServeHTTP(w, r)
		if s.logs != nil && !strings.HasPrefix(r.URL.Path, "/health") && !strings.HasPrefix(r.URL.Path, "/ready") &&
			!strings.HasPrefix(r.URL.Path, "/rpc") {
			s.logs("api", fmt.Sprintf("%s %s → handled", r.Method, r.URL.Path))
		}
	})
}

func writeErr(w http.ResponseWriter, r *http.Request, code int, msg, errType string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	body := map[string]any{}
	if strings.HasPrefix(r.URL.Path, "/v1/messages") {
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

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(200)
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) ready(w http.ResponseWriter, _ *http.Request) {
	// ready = the managed Splash answers
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.implURL()+"/ready", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		w.WriteHeader(503)
		_, _ = w.Write([]byte("splash not ready"))
		return
	}
	w.WriteHeader(200)
	_, _ = w.Write([]byte("ready"))
}

// appModels lists the registry in a shape that answers both dialects on the
// same path: OpenAI's /v1/models (object/created/owned_by) and Anthropic's
// /v1/models (type/display_name/created_at) — each client ignores the
// other's fields.
func (s *Server) appModels(w http.ResponseWriter, _ *http.Request) {
	ms, err := s.st.Models()
	if err != nil {
		writeErr(w, nil, 500, err.Error(), "server_error")
		return
	}
	now := time.Now().Unix()
	out := map[string]any{
		"object": "list",
		"data": func() []map[string]any {
			list := make([]map[string]any, 0, len(ms))
			for _, m := range ms {
				if isDraftModel(m) || isAuxiliaryModel(m) { // helper weights/assets, not standalone models
					continue
				}
				list = append(list, map[string]any{
					"id": m.ID, "object": "model", "created": now, "owned_by": "splashmanager",
					"type": "model", "display_name": m.ID, "created_at": time.Unix(now, 0).UTC().Format(time.RFC3339),
					"served": m.Served, "family": m.Family, "quant": m.Quant, "format": m.Format,
				})
			}
			return list
		}(),
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// isDraftModel reports a model whose id or path names a DFlash2 draft — the
// same pattern the Models view uses (regex /dflash2|draft/i). Drafts are the
// per-model DFlash2 helper weights, not standalone models, so the /v1 and
// /models API lists omit them while the UI's draft picker still sees them.
func isDraftModel(m store.Model) bool {
	s := strings.ToLower(m.ID + " " + m.Path)
	return strings.Contains(s, "dflash2") || strings.Contains(s, "draft")
}

func isAuxiliaryModel(m store.Model) bool {
	family := strings.ToLower(m.Family)
	return strings.Contains(family, "tokenizer") || strings.Contains(family, "audioencoder")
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

// proxy relays everything else to the managed Splash server, streaming
// (SSE included). JSON bodies on the generation paths get the model's
// profile fields injected first (client-set fields always win). A
// generation request for an unloaded registry model triggers a load and
// answers 503 model_not_served with Retry-After; if Splash is down the
// relay answers 503 model_not_served.
func (s *Server) proxy(w http.ResponseWriter, r *http.Request) {
	modelID := ""
	if r.Method == http.MethodPost && genPaths[r.URL.Path] &&
		strings.Contains(r.Header.Get("Content-Type"), "json") {
		modelID = s.applyProfile(r)
	}
	if modelID != "" && s.autoLoad != nil {
		if reason, retry := s.awaitModel(r.Context(), modelID); reason != "" {
			if retry {
				w.Header().Set("Retry-After", "10")
			}
			writeErr(w, r, 503, "model_not_served: "+reason, "server_error")
			return
		}
	}
	target, err := url.Parse(s.implURL())
	if err != nil {
		writeErr(w, r, 503, "splash unavailable", "server_error")
		return
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
		},
		FlushInterval: 50 * time.Millisecond, // stream SSE chunks promptly
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.Header().Set("Retry-After", "5")
			writeErr(w, r, 503, "model_not_served: splash server unreachable", "server_error")
		},
	}
	proxy.ServeHTTP(w, r)
}

// loadWait bounds how long a generation request holds on a model that is
// still loading (large models take minutes).
const loadWait = 15 * time.Minute

// awaitModel holds the request while its model loads, then reports the
// reason it cannot be served ("" = proxy now). It re-checks once a second.
func (s *Server) awaitModel(ctx context.Context, modelID string) (string, bool) {
	deadline := time.Now().Add(loadWait)
	for {
		reason, retry := s.autoLoad(modelID)
		if reason == "" || !retry || time.Now().After(deadline) {
			return reason, retry
		}
		select {
		case <-ctx.Done():
			return reason, retry
		case <-time.After(time.Second):
		}
	}
}

// applyProfile buffers the generation request body, rewrites the bare
// registry model id to the engine's local/<id> name, injects the model's
// profile fields that the client omitted, and swaps the body. Any error,
// or nothing to change, leaves the request untouched.
func (s *Server) applyProfile(r *http.Request) (modelID string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	closeErr := r.Body.Close()
	if err != nil || closeErr != nil {
		r.Body = io.NopCloser(bytes.NewReader(body)) // pass through as-is
		return
	}
	restore := func() { r.Body = io.NopCloser(bytes.NewReader(body)) }

	var obj map[string]any
	if json.Unmarshal(body, &obj) != nil || obj == nil {
		restore()
		return
	}
	modelID, _ = obj["model"].(string)
	// the managed engine speaks one of two namespaces: Splash serves the
	// app's models as local/<registry id>, mlx-serve by the loaded path's
	// basename (the engineModelID hook knows which one is live) — map the
	// request's model to whichever the engine knows
	engineID := ""
	if modelID != "" && s.engineModelID != nil {
		engineID = s.engineModelID(modelID)
	}
	var rewroteTo string
	switch {
	case engineID != "":
		obj["model"] = engineID
		rewroteTo = engineID
	case modelID != "" && !strings.HasPrefix(modelID, "local/"):
		obj["model"] = "local/" + modelID
		rewroteTo = "local/" + modelID
	}
	rewrote := rewroteTo != ""
	injected := []string{}
	if prof, err := s.st.ProfileForModel(modelID); err == nil && len(prof.Fields) > 0 {
		anthropic := strings.HasPrefix(r.URL.Path, "/v1/messages")
		for k, v := range prof.Fields {
			if v == nil || v == "" {
				continue
			}
			if anthropic && !anthropicFields[k] {
				continue
			}
			if _, exists := obj[k]; exists {
				continue // client-set fields always win
			}
			obj[k] = v
			injected = append(injected, k)
		}
	}
	if !rewrote && len(injected) == 0 {
		restore() // body untouched — pass through
		return
	}
	newBody, err := json.Marshal(obj)
	if err != nil {
		restore()
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(newBody))
	r.ContentLength = int64(len(newBody))
	r.Header.Set("Content-Length", strconv.Itoa(len(newBody)))
	if s.logs != nil {
		if rewrote {
			s.logs("api", fmt.Sprintf("model %s → %s", modelID, rewroteTo))
		}
		if len(injected) > 0 {
			s.logs("api", fmt.Sprintf("profile → %s (%s)", modelID, strings.Join(injected, ", ")))
		}
	}
	return modelID
}
