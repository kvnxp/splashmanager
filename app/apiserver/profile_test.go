package apiserver

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"splashmanager/store"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(st, func() string { return "http://127.0.0.1:1" })
}

func post(path string, body map[string]any) *http.Request {
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func bodyMap(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("body not json: %s", b)
	}
	return m
}

func TestApplyProfileInjection(t *testing.T) {
	s := newTestServer(t)
	if err := s.st.SaveProfile(store.Profile{ID: "p", Name: "Precise",
		Fields: map[string]any{"temperature": 0.2, "top_p": 0.9, "reasoning_effort": "high", "min_p": ""}}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetModelProfile("m1", "p"); err != nil {
		t.Fatal(err)
	}

	// client-set fields win; omitted ones are injected
	r := post("/v1/chat/completions", map[string]any{"model": "m1", "temperature": 0.7, "messages": []any{}})
	s.applyProfile(r)
	m := bodyMap(t, r)
	if m["temperature"] != 0.7 {
		t.Fatalf("client temperature overwritten: %v", m["temperature"])
	}
	if m["top_p"] != 0.9 || m["reasoning_effort"] != "high" {
		t.Fatalf("injection missing: %v", m)
	}
	if _, ok := m["min_p"]; ok {
		t.Fatal("empty profile field injected")
	}
	if r.ContentLength <= 0 {
		t.Fatal("content length not updated")
	}
}

func TestApplyProfileDefaultAndDialects(t *testing.T) {
	s := newTestServer(t)
	if err := s.st.SaveProfile(store.Profile{ID: "p", Name: "P",
		Fields: map[string]any{"temperature": 0.3, "min_p": 0.05, "reasoning_effort": "low", "seed": -1}}); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetSetting("default_profile", "p"); err != nil {
		t.Fatal(err)
	}

	// default profile applies to unassigned models (OpenAI dialect: all fields)
	r := post("/v1/chat/completions", map[string]any{"model": "other"})
	s.applyProfile(r)
	m := bodyMap(t, r)
	if m["temperature"] != 0.3 || m["reasoning_effort"] != "low" || m["seed"] != float64(-1) {
		t.Fatalf("openai injection: %v", m)
	}

	// Anthropic dialect: only temperature/top_p/top_k
	r2 := post("/v1/messages", map[string]any{"model": "other"})
	s.applyProfile(r2)
	m2 := bodyMap(t, r2)
	if m2["temperature"] != 0.3 {
		t.Fatalf("anthropic temperature: %v", m2)
	}
	if _, ok := m2["reasoning_effort"]; ok {
		t.Fatal("reasoning_effort injected on Anthropic dialect")
	}
	if _, ok := m2["min_p"]; ok {
		t.Fatal("min_p injected on Anthropic dialect")
	}
}

func TestApplyProfileNoProfilePassesThrough(t *testing.T) {
	s := newTestServer(t)
	r := post("/v1/chat/completions", map[string]any{"model": "x", "temperature": 1})
	before, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(before))
	s.applyProfile(r)
	after, _ := io.ReadAll(r.Body)
	if !bytes.Equal(before, after) {
		t.Fatalf("body changed without profile: %s", after)
	}
}
