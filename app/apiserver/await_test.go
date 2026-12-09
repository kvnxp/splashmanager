package apiserver

import (
	"context"
	"testing"
	"time"
)

func TestAwaitModelHoldsUntilLoaded(t *testing.T) {
	calls := 0
	s := &Server{}
	s.SetAutoLoad(func(string) (string, bool) {
		calls++
		if calls < 3 {
			return "model loading", true
		}
		return "", false
	})
	reason, retry := s.awaitModel(context.Background(), "m1")
	if reason != "" || retry {
		t.Fatalf("a request must proxy once the model is ready, got %q %v", reason, retry)
	}
	if calls != 3 {
		t.Fatalf("the relay must re-check while loading, checked %d times", calls)
	}
}

func TestAwaitModelReturnsFailureAtOnce(t *testing.T) {
	calls := 0
	s := &Server{}
	s.SetAutoLoad(func(string) (string, bool) {
		calls++
		return "load failed — see Logs", false
	})
	start := time.Now()
	reason, retry := s.awaitModel(context.Background(), "m1")
	if reason == "" || retry || calls != 1 || time.Since(start) > time.Second {
		t.Fatalf("a failed load must answer at once: %q %v calls=%d", reason, retry, calls)
	}
}
