package splash

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"splashmanager/store"
)

// contextWithTimeout is a small helper for the slots endpoints.
func contextWithTimeout(d time.Duration) (ctx context.Context, cancel context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

// Slot sessions: llama.cpp's slot save/restore persists a slot's KV state —
// a conversation or long context in progress — to disk under the model's
// slot-save directory (<DataDir>/slots/<model>, default on) and restores it
// later. The app wraps the engine's /slots endpoints with a session library:
// save the current slot, list saved sessions, restore into a slot, delete.

// SlotState is one engine slot's live view from GET /slots.
type SlotState struct {
	ID            int    `json:"id"`
	Processing    bool   `json:"processing"`
	Tokens        int64  `json:"tokens"`
	Context       int64  `json:"context"`
	PromptPreview string `json:"prompt_preview"` // first ~120 chars, "" when idle
}

// Session is one saved slot-state file in <DataDir>/slots.
type Session struct {
	Name    string    `json:"name"`
	Bytes   int64     `json:"bytes"`
	ModTime time.Time `json:"mod_time"`
}

// sessionsDir resolves the saved-session directory: the running model's
// slot-save path (recorded as the slot_save_dir setting at launch — the
// engine writes its state files there), falling back to the legacy flat
// <DataDir>/slots directory. Overridable for tests.
var sessionsDir = func() string { return filepath.Join(store.DataDir(), "slots") }

// currentSessionsDir reads the running model's slot-save directory from
// the settings, falling back to the legacy flat dir.
func (a API) currentSessionsDir() string {
	if a.svc != nil && a.svc.st != nil {
		if v, err := a.svc.st.GetSetting("slot_save_dir"); err == nil && v != "" {
			return v
		}
	}
	return sessionsDir()
}

var sessionNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// checkSessionName refuses path tricks (the engine refuses them too, but
// the file side is ours).
func checkSessionName(name string) error {
	if !sessionNameRe.MatchString(name) {
		return fmt.Errorf("session name must be [A-Za-z0-9._-], no separators")
	}
	return nil
}

// Slots reads the engine's live slot list. Errors when no engine runs or
// the kind is not llama.cpp (the other engines have no slots).
func (a API) Slots() ([]SlotState, error) {
	if err := a.slotEngine(); err != nil {
		return nil, err
	}
	var r struct {
		Slots []struct {
			ID           int    `json:"id"`
			IsProcessing bool   `json:"is_processing"`
			NTokens      int64  `json:"n_tokens"`
			NCtx         int64  `json:"n_ctx"`
			Prompt       string `json:"prompt"`
		} `json:"slots"`
	}
	ctx := 3 * time.Second
	dl, cancel := contextWithTimeout(ctx)
	defer cancel()
	if err := a.svc.client.do(dl, "/slots", &r); err != nil {
		return nil, err
	}
	out := make([]SlotState, 0, len(r.Slots))
	for _, s := range r.Slots {
		p := strings.TrimSpace(s.Prompt)
		p = strings.Join(strings.Fields(p), " ")
		if len(p) > 120 {
			p = p[:120] + "…"
		}
		out = append(out, SlotState{
			ID: s.ID, Processing: s.IsProcessing,
			Tokens: s.NTokens, Context: s.NCtx,
			PromptPreview: p,
		})
	}
	return out, nil
}

// SaveSlot persists slot id's KV state under the given session name.
func (a API) SaveSlot(slot int, name string) error {
	if err := a.slotEngine(); err != nil {
		return err
	}
	if err := checkSessionName(name); err != nil {
		return err
	}
	return a.slotAction(slot, "save", name)
}

// RestoreSlot loads a saved session into slot id (replacing its state).
func (a API) RestoreSlot(slot int, name string) error {
	if err := a.slotEngine(); err != nil {
		return err
	}
	if err := checkSessionName(name); err != nil {
		return err
	}
	return a.slotAction(slot, "restore", name)
}

// slotAction POSTs the engine's slots action endpoint.
func (a API) slotAction(slot int, action string, name string) error {
	ctx, cancel := contextWithTimeout(60 * time.Second)
	defer cancel()
	var out map[string]any
	return a.svc.client.do(ctx, fmt.Sprintf("/slots/%d?action=%s&filename=%s", slot, action, name), &out)
}

// ListSessions returns the saved session files (newest first).
func (a API) ListSessions() ([]Session, error) {
	entries, err := os.ReadDir(a.currentSessionsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return []Session{}, nil
		}
		return nil, err
	}
	out := []Session{}
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Session{Name: e.Name(), Bytes: fi.Size(), ModTime: fi.ModTime()})
	}
	// newest first
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].ModTime.After(out[j-1].ModTime); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// DeleteSession removes one saved session file.
func (a API) DeleteSession(name string) error {
	if err := checkSessionName(name); err != nil {
		return err
	}
	return os.Remove(filepath.Join(a.currentSessionsDir(), name))
}

// slotEngine guards the kind and the engine's own endpoint flag.
func (a API) slotEngine() error {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return fmt.Errorf("no engine running")
	}
	pm.mu.Lock()
	kind := pm.curKind
	pm.mu.Unlock()
	if kind != EngineLlamaCpp {
		return fmt.Errorf("sessions need llama.cpp serving (slot persistence is on by default)")
	}
	return nil
}
