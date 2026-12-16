package splash

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlotsParse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if r := recover(); r != nil {
			t.Fatal(r)
		}
		w.Write([]byte(`{"slots":[{"id":0,"is_processing":true,"n_tokens":1024,"n_ctx":131072,"prompt":"  the  quick   brown fox  "},{"id":1,"is_processing":false,"n_tokens":0,"n_ctx":131072,"prompt":""}]}`))
	}))
	defer srv.Close()
	api := newEngineTestService(t)
	api.svc.SetBase(srv.URL)
	// force the llama.cpp kind for the guard
	api.svc.pm.mu.Lock()
	api.svc.pm.curKind = EngineLlamaCpp
	api.svc.pm.mu.Unlock()
	slots, err := api.Slots()
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 2 || slots[0].ID != 0 || !slots[0].Processing || slots[0].Tokens != 1024 {
		t.Fatalf("slots: %+v", slots)
	}
	if slots[0].PromptPreview != "the quick brown fox" {
		t.Fatalf("preview: %q", slots[0].PromptPreview)
	}
}

func TestSlotActionsAndSessions(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/slots/0" && r.URL.Query().Get("action") == "save":
			gotPath = r.URL.RawQuery
			w.Write([]byte(`{"id":0,"filename":"x"}`))
		case r.URL.Path == "/slots/0" && r.URL.Query().Get("action") == "restore":
			gotPath = r.URL.RawQuery
			w.Write([]byte(`{"id":0,"filename":"x"}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	api := newEngineTestService(t)
	api.svc.SetBase(srv.URL)
	api.svc.pm.mu.Lock()
	api.svc.pm.curKind = EngineLlamaCpp
	api.svc.pm.mu.Unlock()
	if err := api.SaveSlot(0, "session-a"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "action=save&filename=session-a" {
		t.Fatalf("save query: %q", gotPath)
	}
	if err := api.RestoreSlot(0, "session-a"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "action=restore&filename=session-a" {
		t.Fatalf("restore query: %q", gotPath)
	}
	// name validation
	if err := api.SaveSlot(0, "../evil"); err == nil {
		t.Fatal("path traversal must be refused")
	}
	// sessions dir round trip (no store attached → legacy flat dir)
	dir := t.TempDir()
	old := sessionsDir
	sessionsDir = func() string { return dir }
	defer func() { sessionsDir = old }()
	if got := api.currentSessionsDir(); got != dir {
		t.Fatalf("sessions dir: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ss, err := api.ListSessions()
	if err != nil || len(ss) != 1 || ss[0].Name != "b.bin" || ss[0].Bytes != 1 {
		t.Fatalf("sessions: %+v %v", ss, err)
	}
	if err := api.DeleteSession("b.bin"); err != nil {
		t.Fatal(err)
	}
	if ss, _ := api.ListSessions(); len(ss) != 0 {
		t.Fatalf("delete failed: %+v", ss)
	}
	if err := api.DeleteSession("../../etc/passwd"); err == nil {
		t.Fatal("traversal must be refused")
	}
	_ = strings.TrimSpace("")
}

// store_SessionsDir resets the override (the tests below swap it).
// store_SessionsDir is only referenced by the test above
var _ = 0
