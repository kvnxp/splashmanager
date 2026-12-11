// Package routerstate defines the contract between the SplashManager app
// and the standalone splashrouter daemon: a JSON state file the app writes
// (atomically) whenever the engine lifecycle or the API settings change,
// and the router polls. The router reads everything it needs from here —
// no IPC, no shared process.
package routerstate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// State is the router's whole world: where the engine lives, whether one
// is alive, the API settings, and where the dev web server is.
type State struct {
	// EngineBase is the live engine's base URL ("" = none).
	EngineBase string `json:"engine_base"`
	// EngineAlive reports a running engine right now. The router stays up
	// while this is true even with the app gone; when it clears and the
	// app process is dead, the router exits.
	EngineAlive bool `json:"engine_alive"`
	// LoadedModel is the registry id of the loaded model ("" = none) and
	// EngineID the engine's own id for it ("" = the engine speaks the
	// local/<id> namespace). Generation requests naming LoadedModel are
	// rewritten to EngineID before proxying.
	LoadedModel string `json:"loaded_model"`
	EngineID    string `json:"engine_id"`
	// APIKey guards the API ("" = auth off).
	APIKey string `json:"api_key"`
	// Port is the router's listen port; Addrs are extra listen IPs.
	Port  int      `json:"port"`
	Addrs []string `json:"addrs"`
	// DevURL is the Vite dev server the router proxies GET / to when it
	// is reachable ("" or unreachable = 404).
	DevURL string `json:"dev_url"`
	// CaptureBodies makes the router keep truncated request/response
	// bodies in the /v1/* request ring (opt-in from the app settings).
	CaptureBodies bool `json:"capture_bodies"`
	// UIPort is the embedded relay (ui_port): the router proxies the
	// browser bridge paths (/rpc, /events, /auth, /shim.js) there so the
	// Vite page works in a regular browser.
	UIPort int `json:"ui_port"`
	// AppPID is the app process that spawned the router — its death
	// (together with a dead engine) is the router's exit signal.
	AppPID int `json:"app_pid"`
	// UpdatedAt is a unix-seconds stamp of the last write.
	UpdatedAt int64 `json:"updated_at"`
}

// Path returns the state file location: <DataDir>/router.json.
func Path() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "splashmanager", "router.json")
}

// Write stores s atomically (temp file + rename) at the default path with
// a fresh timestamp.
func Write(s State) error { return WriteTo(Path(), s) }

// WriteTo stores s atomically at an explicit path with a fresh timestamp.
func WriteTo(path string, s State) error {
	s.UpdatedAt = time.Now().Unix()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Read loads the state file at the default path. A missing file yields the
// zero State and os.ErrNotExist.
func Read() (State, error) { return ReadFrom(Path()) }

// ReadFrom loads the state file at an explicit path.
func ReadFrom(path string) (State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return State{}, err
	}
	return s, nil
}
