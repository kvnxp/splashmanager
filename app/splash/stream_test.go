package splash

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"splashmanager/store"
)

func TestRunStreamsEngineOutput(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := NewService("http://127.0.0.1:8000")
	svc.SetStore(st)
	pm := svc.pm

	var mu sync.Mutex
	var lines []string
	pm.SetLogSink(func(text string) {
		mu.Lock()
		lines = append(lines, text)
		mu.Unlock()
	})

	// a fake engine that prints lines and exits with an error
	script := filepath.Join(dir, "fake-engine.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho 'error: cannot prepare X'\necho 'second line'\nexit 3\n"), 0o755)

	quit := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pm.run(script, nil, nil, make(chan struct{}), ctx, quit)

	// wait for the two runs (retry-once) to finish
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(lines)
		mu.Unlock()
		if n >= 6 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	// each run logs its command line, then the engine's two output lines
	if len(lines) < 6 {
		t.Fatalf("want 6 lines (2 runs x [cmd line + 2]), got %d: %v", len(lines), lines)
	}
	if !strings.HasPrefix(lines[0], "$ ") || !contains(lines[0], script) {
		t.Fatalf("first line should be the launch command line: %q", lines[0])
	}
	if lines[1] != "error: cannot prepare X" || lines[2] != "second line" {
		t.Fatalf("unexpected first run lines: %q, %q", lines[1], lines[2])
	}
	if got := pm.LastError(); got == "" || !contains(got, "cannot prepare X") {
		t.Fatalf("LastError missing the failure output: %q", got)
	}
	fmt.Println("OK", lines)
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
