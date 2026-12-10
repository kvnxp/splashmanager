// Web UI serving and the network bridge that stands in for the in-process
// mygo host bridge: the relay serves the app's own page at /, and the page
// talks to Go through POST /rpc (calls) and GET /events (SSE push).
package apiserver

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"reflect"
	"strings"
	"sync"
)

//go:embed all:ui
var uiFS embed.FS

// ---- UI shell (public: the page contains no secrets; data flows through
// the authed /rpc and /events) ----

// indexHTML is the built index.html with the web bridge shim injected
// before </head> — a classic script, so it runs before the app's module
// bundle and can install globalThis.mygo first.
func indexHTML() (string, bool) {
	b, err := uiFS.ReadFile("ui/index.html")
	if err != nil {
		return "", false
	}
	return strings.Replace(string(b), "</head>", `<script src="/shim.js"></script>
</head>`, 1), true
}

// webStatic serves one static file of the built frontend by path.
func webStatic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	b, err := uiFS.ReadFile("ui/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mimeFor(name))
	// The web bridge must never be served stale: a cached shim from before the
	// key-protected overlay existed leaves the remote browser without a login
	// prompt, so always revalidate JS and the HTML entrypoint.
	switch {
	case strings.HasSuffix(name, ".js"), strings.HasSuffix(name, ".html"):
		w.Header().Set("Cache-Control", "no-store")
	}
	_, _ = w.Write(b)
}

func mimeFor(name string) string {
	switch {
	case strings.HasSuffix(name, ".js"):
		return "text/javascript"
	case strings.HasSuffix(name, ".css"):
		return "text/css"
	case strings.HasSuffix(name, ".html"):
		return "text/html"
	case strings.HasSuffix(name, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(name, ".map") || strings.HasSuffix(name, ".json"):
		return "application/json"
	case strings.HasSuffix(name, ".ico"):
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}

// webRoot serves the UI shell to browsers; anything else (curl, API clients)
// falls through to the authed API mux, so GET / without a browser Accept
// keeps proxying to the engine.
func (s *Server) webRoot(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if r.URL.Path == "/" && strings.Contains(r.Header.Get("Accept"), "text/html") {
		if html, ok := indexHTML(); ok {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(html))
			return
		}
	}
	next.ServeHTTP(w, r)
}

// authStatus tells the page whether the relay is key-protected.
func (s *Server) authStatus(w http.ResponseWriter, _ *http.Request) {
	cfg := s.Config()
	_ = json.NewEncoder(w).Encode(map[string]bool{"required": cfg.APIKey != ""})
}

// ---- RPC: JSON calls into the registered Go values, by the same
// "<Type>.<Method>" names the page already uses (API.SplashBase, ...) ----

type RPC struct {
	mu    sync.RWMutex
	types map[string]reflect.Value
}

func NewRPC() *RPC { return &RPC{types: map[string]reflect.Value{}} }

// Register makes v's exported methods callable as "<typeName>.<Method>".
func (r *RPC) Register(typeName string, v any) {
	r.mu.Lock()
	r.types[typeName] = reflect.ValueOf(v)
	r.mu.Unlock()
}

var errType = reflect.TypeOf((*error)(nil)).Elem()

// Dispatch resolves the method, unmarshals the JSON args into its
// parameters and returns the first non-error result (JSON-encodable by
// construction: the same values the in-process bridge marshals).
func (r *RPC) Dispatch(name string, args []json.RawMessage) (any, error) {
	typeName, method, ok := strings.Cut(name, ".")
	if !ok {
		return nil, fmt.Errorf("bad method name %q", name)
	}
	r.mu.RLock()
	tv, known := r.types[typeName]
	r.mu.RUnlock()
	if !known {
		return nil, fmt.Errorf("unknown type %q", typeName)
	}
	mv := tv.MethodByName(method)
	if !mv.IsValid() {
		return nil, fmt.Errorf("unknown method %q", name)
	}
	n := mv.Type().NumIn()
	in := make([]reflect.Value, n)
	for i := 0; i < n; i++ {
		in[i] = reflect.New(mv.Type().In(i)).Elem()
		if i < len(args) && string(args[i]) != "null" {
			if err := json.Unmarshal(args[i], in[i].Addr().Interface()); err != nil {
				return nil, fmt.Errorf("arg %d of %s: %w", i, name, err)
			}
		}
	}
	out := mv.Call(in)
	for _, o := range out {
		if o.Type() == errType {
			if !o.IsNil() {
				return nil, o.Interface().(error)
			}
			continue
		}
		if o.Kind() == reflect.Interface && o.IsNil() {
			continue
		}
		return o.Interface(), nil
	}
	return nil, nil
}

// ---- Event fan-out over SSE ----

type Hub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

func NewHub() *Hub { return &Hub{clients: map[chan []byte]struct{}{}} }

// Publish fans a named event to every attached client.
func (h *Hub) Publish(name string, payload any) {
	b, err := json.Marshal(map[string]any{"name": name, "payload": payload})
	if err != nil {
		return
	}
	h.mu.Lock()
	for ch := range h.clients {
		select {
		case ch <- b:
		default: // slow client: drop, it re-syncs on its next poll
		}
	}
	h.mu.Unlock()
}

func (h *Hub) attach() chan []byte {
	ch := make(chan []byte, 32)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) detach(ch chan []byte) {
	h.mu.Lock()
	delete(h.clients, ch)
	h.mu.Unlock()
}

// events streams hub events to one SSE client (authed: Bearer header or
// ?key= — EventSource cannot set headers).
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	cfg := s.Config()
	if cfg.APIKey != "" && r.Header.Get("Authorization") != "Bearer "+cfg.APIKey &&
		r.URL.Query().Get("key") != cfg.APIKey {
		http.Error(w, "invalid api key", http.StatusUnauthorized)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	fl.Flush()
	ch := s.hub.attach()
	defer s.hub.detach(ch)
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// rpcCall handles one JSON call: {"method":"API.X","args":[...]} →
// {"ok":true,"value":...} or the dialect-shaped 4xx/5xx.
func (s *Server) rpcCall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Method string            `json:"method"`
		Args   []json.RawMessage `json:"args"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, 400, "bad request", "invalid_request_error")
		return
	}
	value, err := s.rpc.Dispatch(req.Method, req.Args)
	if err != nil {
		writeErr(w, r, 400, err.Error(), "invalid_request_error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "value": value})
}

// uiAssets returns the built frontend's /assets directory (nil if the
// frontend has not been built into this binary).
func uiAssets() (fs.FS, error) { return fs.Sub(uiFS, "ui/assets") }
