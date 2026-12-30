package splash

import "testing"

func TestStaleBuild(t *testing.T) {
	cases := []struct {
		ours, theirs string
		want         bool
	}{
		{"abc", "abc", false}, // same build: adopt
		{"abc", "def", true},  // another build: replace
		{"abc", "", true},     // pre-build-ID daemon: replace
		{"", "abc", false},    // app build unknown: adopt blindly
		{"", "", false},       // both unknown: adopt (never kill our own)
	}
	for _, c := range cases {
		if got := staleBuild(c.ours, c.theirs); got != c.want {
			t.Errorf("staleBuild(%q, %q) = %v, want %v", c.ours, c.theirs, got, c.want)
		}
	}
}
