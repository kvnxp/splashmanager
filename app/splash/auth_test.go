package splash

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestClientAuthKey: the poller sends the engine's bearer token when the
// --api-key engine option is set, and nothing when it is not.
func TestClientAuthKey(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()

	c := NewSplashClient(srv.URL)
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "" {
		t.Fatalf("no key must send no auth, got %q", gotAuth)
	}
	c.SetAuthKey("sk-test")
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("key must send Bearer auth, got %q", gotAuth)
	}
}
