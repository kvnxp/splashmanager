package splash

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// TestProviderListsLive hits the real HuggingFace and ModelScope APIs.
// Runs only with SPLASH_E2E=1 (network, rate limits).
func TestProviderListsLive(t *testing.T) {
	if os.Getenv("SPLASH_E2E") == "" {
		t.Skip("set SPLASH_E2E=1 to run the live provider listing")
	}
	api := newEngineTestService(t)
	hf, err := api.ListHFModels()
	if err != nil || len(hf) == 0 || hf[0].ID == "" {
		t.Fatalf("HF live list: %d %v", len(hf), err)
	}
	ms, err := api.ListModelScopeModels()
	if err != nil || len(ms) == 0 || ms[0].ID == "" {
		t.Fatalf("ModelScope live list: %d %v", len(ms), err)
	}
	t.Logf("HF first: %s (%s, %d downloads)", hf[0].ID, hf[0].Sub, hf[0].Downloads)
	t.Logf("MS first: %s (%s, %d downloads)", ms[0].ID, ms[0].Sub, ms[0].Downloads)
}

func TestListHFModels(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`[
  {"id":"a/b","pipeline_tag":"text-generation","downloads":123,"tags":["license:apache-2.0"]},
  {"id":"c/d","downloads":45,"tags":["license:mit"]}
]`))
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	if err := api.SetDownloadKeys("hf_tok", ""); err != nil {
		t.Fatal(err)
	}
	ms, err := api.ListHFModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 {
		t.Fatalf("want 2 models, got %d", len(ms))
	}
	if ms[0].ID != "a/b" || ms[0].Sub != "text-generation" || ms[0].Downloads != 123 {
		t.Fatalf("model 0: %+v", ms[0])
	}
	if ms[1].Sub != "mit" { // no pipeline_tag: falls back to the license tag
		t.Fatalf("model 1 sub: %q", ms[1].Sub)
	}
	if gotAuth != "Bearer hf_tok" {
		t.Fatalf("auth header: %q", gotAuth)
	}
}

func TestListModelScopeModels(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`{"success":true,"data":{"models":[
  {"id":"iic/x","license":"Apache License 2.0","downloads":300,"file_size":4033603,"tasks":["asr"]},
  {"id":"iic/y","downloads":10}
]}}`))
	}))
	defer srv.Close()
	old := msModelURL
	msModelURL = srv.URL
	defer func() { msModelURL = old }()

	api := newEngineTestService(t)
	ms, err := api.ListModelScopeModels()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 {
		t.Fatalf("want 2 models, got %d", len(ms))
	}
	if ms[0].ID != "iic/x" || ms[0].Sub != "asr · Apache License 2.0" || ms[0].Size != 4033603 || ms[0].Downloads != 300 {
		t.Fatalf("model 0: %+v", ms[0])
	}
	if gotAuth != "" {
		t.Fatalf("no token must send no auth header, got %q", gotAuth)
	}
}

func TestProviderListErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusForbidden)
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	if _, err := api.ListHFModels(); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("want a 403 error, got %v", err)
	}
	// the modelscope envelope reports failure inside a 200 body
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"success":false}`))
	}))
	defer srv2.Close()
	oldMS := msModelURL
	msModelURL = srv2.URL
	defer func() { msModelURL = oldMS }()
	if _, err := api.ListModelScopeModels(); err == nil || !strings.Contains(err.Error(), "not successful") {
		t.Fatalf("want an envelope-failure error, got %v", err)
	}
}

func TestDownloadKeysRoundTrip(t *testing.T) {
	api := newEngineTestService(t)
	keys, err := api.DownloadKeys()
	if err != nil {
		t.Fatal(err)
	}
	if keys.HF != "" || keys.ModelScope != "" {
		t.Fatalf("fresh store must be empty: %+v", keys)
	}
	if err := api.SetDownloadKeys("hf1", "ms1"); err != nil {
		t.Fatal(err)
	}
	keys, err = api.DownloadKeys()
	if err != nil {
		t.Fatal(err)
	}
	if keys.HF != "hf1" || keys.ModelScope != "ms1" {
		t.Fatalf("round trip: %+v", keys)
	}
	if err := api.SetDownloadKeys("hf2", ""); err != nil { // empty clears
		t.Fatal(err)
	}
	keys, _ = api.DownloadKeys()
	if keys.HF != "hf2" || keys.ModelScope != "" {
		t.Fatalf("clear: %+v", keys)
	}
}
