package logbuf

import "testing"

func TestClear(t *testing.T) {
	b := New()
	b.Push("app", "one\ntwo")
	if got := len(b.Recent(0)); got != 2 {
		t.Fatalf("before clear: %d lines, want 2", got)
	}
	ch := b.Subscribe()
	b.Clear()
	if got := b.Recent(0); len(got) != 0 {
		t.Fatalf("after Clear: %v, want empty", got)
	}
	// subscribers stay subscribed: lines pushed after the clear still land
	b.Push("app", "three")
	select {
	case l := <-ch:
		if l.Text != "three" {
			t.Fatalf("subscriber got %q, want three", l.Text)
		}
	default:
		t.Fatal("subscriber got nothing after Clear + Push")
	}
	if got := len(b.Recent(0)); got != 1 {
		t.Fatalf("after clear + push: %d lines, want 1", got)
	}
}
