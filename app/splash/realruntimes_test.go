package splash

// Verification against the Splash runtimes installed on this machine.
// Skips paths that do not exist (and the whole test when none do), so it
// stays harmless on other machines.

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestRealRuntimes(t *testing.T) {
	cases := []string{
		"/Applications/Splash.app",
		"/Applications/Splash.app/Contents/Resources/splash/engine/splash",
		"/Users/kvnxp/Projects/llm/splash-1.7.3-m1-arm64-macos26/engine/splash",
		"/Users/kvnxp/Projects/llm/splash-1.7.3-m1-arm64-macos26/splash",
		"/Users/kvnxp/Documents/omlx/splash-1.5.0-m1-arm64-macos26/engine/splash",
	}
	checked := 0
	for _, c := range cases {
		if _, err := os.Stat(c); err != nil {
			t.Logf("%s — not present, skipped", c)
			continue
		}
		checked++
		bin, args, err := launchCmd(c)
		if err != nil {
			t.Errorf("%s → ERROR %v", c, err)
			continue
		}
		t.Logf("%s → %s %v", c, bin, args)
		// smoke: the resolved command must answer `serve --help`
		full := append(append([]string{}, args...), "serve", "--help")
		out, err := exec.Command(bin, full...).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "usage: splash serve") {
			t.Errorf("%s → resolved command failed serve --help: %v\n%s", c, err, out)
		}
	}
	if checked == 0 {
		t.Skip("no Splash runtimes installed at the known paths")
	}
}
