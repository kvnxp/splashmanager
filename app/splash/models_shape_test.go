package splash

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestModelsShapes: the client reads Splash's data envelope and
// llama-server's Ollama-style list alike (b12902 regression).
func TestModelsShapes(t *testing.T) {
	splash := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"data":[{"id":"local/m1","served":true},{"id":"m2","served":false}]}`))
	}))
	defer splash.Close()
	ms, err := NewSplashClient(splash.URL).Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 || ms[0].ID != "local/m1" || !ms[0].Served || ms[1].Served {
		t.Fatalf("splash shape: %+v", ms)
	}
	llama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"models":[{"name":"unsloth/gpt-oss-20b-GGUF","model":"unsloth/gpt-oss-20b-GGUF"}]}`))
	}))
	defer llama.Close()
	ms, err = NewSplashClient(llama.URL).Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].ID != "unsloth/gpt-oss-20b-GGUF" || !ms[0].Served {
		t.Fatalf("llama shape: %+v", ms)
	}
	// llama.cpp's real b12902 response carries BOTH data and models, with
	// no served field — every entry counts as served
	both := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"models":[{"name":"unsloth/gpt-oss-20b-GGUF"}],"object":"list","data":[{"id":"unsloth/gpt-oss-20b-GGUF"}]}`))
	}))
	defer both.Close()
	ms, err = NewSplashClient(both.URL).Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].ID != "unsloth/gpt-oss-20b-GGUF" || !ms[0].Served {
		t.Fatalf("both-shapes response: %+v", ms)
	}
	// splash's explicit served:false must stay false
	servedFalse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"data":[{"id":"m1","served":false}]}`))
	}))
	defer servedFalse.Close()
	ms, err = NewSplashClient(servedFalse.URL).Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].Served {
		t.Fatalf("explicit false: %+v", ms)
	}
}
