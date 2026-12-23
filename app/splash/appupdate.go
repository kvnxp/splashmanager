package splash

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// App self-update: check GitHub releases for a newer SplashManager and
// install it in place — download the release's .app zip asset, verify
// its SHA-256 against the release SHA256SUMS, swap the bundle via a
// detached helper (keeping a backup), and reopen updated. The release
// workflow publishes splashmanager-<version>-arm64.zip next to the DMG.

// Overridable in tests.
var (
	latestReleaseURL = "https://api.github.com/repos/kvnxp/splashmanager/releases/latest"
	// currentAppVersionFn / appBundleWritableFn are the own-bundle probes.
	currentAppVersionFn = readOwnAppVersion
	appBundleWritableFn = ownBundleWritable
)

// AppUpdateInfo is the frontend's view of the update check: Latest is
// empty when no newer release exists. Writable is false when this copy
// cannot replace its own bundle (not in a bundle, or no write access to
// its parent folder) — the UI then offers the release page instead.
type AppUpdateInfo struct {
	Current  string `json:"current"`
	Latest   string `json:"latest"`
	HTMLURL  string `json:"html_url"`
	Writable bool   `json:"writable"`
}

// appRelease is the parsed latest GitHub release (assets resolved).
type appRelease struct {
	Version string
	HTMLURL string
	ZipURL  string
	ZipName string
	SumsURL string
}

// ownAppBundle resolves the .app bundle containing this executable
// (<bundle>/Contents/MacOS/<binary>). ok=false when not running from a
// bundle (go run, tests, mygo dev server process).
func ownAppBundle() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	if filepath.Base(dir) != "MacOS" {
		return "", false
	}
	bundle := filepath.Dir(filepath.Dir(dir))
	if !strings.HasSuffix(filepath.Base(bundle), ".app") {
		return "", false
	}
	return bundle, true
}

// readOwnAppVersion reads CFBundleShortVersionString from the own
// bundle's Info.plist (the release workflow injects the tag version
// there via mygo.config.ts). "" when not running from a bundle.
func readOwnAppVersion() string {
	bundle, ok := ownAppBundle()
	if !ok {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(bundle, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	return parsePlistShortVersion(b)
}

// parsePlistShortVersion extracts the string value following the
// CFBundleShortVersionString key in an XML plist.
func parsePlistShortVersion(plist []byte) string {
	key := strings.Index(string(plist), "CFBundleShortVersionString")
	if key < 0 {
		return ""
	}
	rest := string(plist)[key:]
	open := strings.Index(rest, "<string>")
	if open < 0 {
		return ""
	}
	rest = rest[open+len("<string>"):]
	end := strings.Index(rest, "</string>")
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:end])
}

// ownBundleWritable reports whether the bundle's parent folder accepts
// writes (the swap renames the bundle there). False outside a bundle.
func ownBundleWritable() bool {
	bundle, ok := ownAppBundle()
	if !ok {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(bundle), ".splash-update-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// compareSemver compares dotted versions numerically (-1/0/1). A
// leading "v" is ignored; a bare release outranks a prerelease of the
// same core (1.2.3 > 1.2.3-beta). Missing components count as 0.
func compareSemver(a, b string) int {
	core := func(v string) ([]int, string) {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		pre := ""
		if i := strings.IndexByte(v, '-'); i >= 0 {
			pre, v = v[i+1:], v[:i]
		}
		parts := strings.Split(v, ".")
		nums := make([]int, len(parts))
		for i, p := range parts {
			n, _ := strconv.Atoi(p)
			nums[i] = n
		}
		return nums, pre
	}
	an, apre := core(a)
	bn, bpre := core(b)
	for i := 0; i < len(an) || i < len(bn); i++ {
		var x, y int
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case apre == "" && bpre != "":
		return 1
	case apre != "" && bpre == "":
		return -1
	}
	return 0
}

// fetchLatestAppRelease reads the latest GitHub release and resolves
// the .app zip / SHA256SUMS assets (either may be empty on old
// releases that predate the zip asset).
func fetchLatestAppRelease() (*appRelease, error) {
	req, err := http.NewRequest(http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "splashmanager")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github releases: %s", resp.Status)
	}
	var raw struct {
		Tag    string `json:"tag_name"`
		HTML   string `json:"html_url"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	rel := &appRelease{Version: strings.TrimPrefix(raw.Tag, "v"), HTMLURL: raw.HTML}
	for _, a := range raw.Assets {
		switch {
		case a.Name == "SHA256SUMS":
			rel.SumsURL = a.URL
		case strings.HasPrefix(a.Name, "splashmanager-") && strings.HasSuffix(a.Name, "-arm64.zip"):
			rel.ZipName, rel.ZipURL = a.Name, a.URL
		}
	}
	return rel, nil
}

// AppVersion returns the running app's version ("" outside a bundle).
func (a API) AppVersion() (string, error) {
	return currentAppVersionFn(), nil
}

// AppUpdateInfo reports the running version against the latest GitHub
// release. Latest stays empty when the release is not newer (or the
// check fails — the error is returned alongside).
func (a API) AppUpdateInfo() (AppUpdateInfo, error) {
	info := AppUpdateInfo{Current: currentAppVersionFn(), Writable: appBundleWritableFn()}
	rel, err := fetchLatestAppRelease()
	if err != nil {
		return info, err
	}
	if info.Current == "" || compareSemver(rel.Version, info.Current) > 0 {
		info.Latest = rel.Version
		info.HTMLURL = rel.HTMLURL
	}
	return info, nil
}

var appUpdateBusy atomic.Bool

// InstallAppUpdate starts the in-place update in the background
// (progress in the Logs "updates" filter). It errors synchronously
// when this copy cannot replace itself; the UI offers the release
// page in that case (AppUpdateInfo.Writable). On success this app
// quits (front exit: the engine/router keep serving) and a detached
// helper swaps the bundle and reopens the updated app.
func (a API) InstallAppUpdate() error {
	bundle, ok := ownAppBundle()
	if !ok {
		return fmt.Errorf("not running from an app bundle — download the update from the release page")
	}
	if !appBundleWritableFn() {
		return fmt.Errorf("app bundle is not writable — download the update from the release page")
	}
	if !appUpdateBusy.CompareAndSwap(false, true) {
		return fmt.Errorf("an app update is already running")
	}
	go a.installAppUpdate(bundle)
	return nil
}

func (a API) installAppUpdate(bundle string) {
	defer appUpdateBusy.Store(false)
	logf := func(format string, args ...any) {
		a.svc.pushLog("updates", fmt.Sprintf(format, args...))
	}
	fail := func(err error) { logf("update failed: %v", err) }

	rel, err := fetchLatestAppRelease()
	if err != nil {
		fail(err)
		return
	}
	if rel.ZipURL == "" {
		fail(fmt.Errorf("release %s has no .app zip asset", rel.Version))
		return
	}
	if rel.SumsURL == "" {
		fail(fmt.Errorf("release %s has no SHA256SUMS", rel.Version))
		return
	}
	tmp, err := os.MkdirTemp("", "splashmanager-update-*")
	if err != nil {
		fail(err)
		return
	}
	// tmp is deliberately not deferred-removed: on success the swap
	// helper owns it and cleans up; failure paths remove it explicitly.
	cleanup := func() { _ = os.RemoveAll(tmp) }

	zipPath := filepath.Join(tmp, rel.ZipName)
	logf("downloading SplashManager %s (%s)", rel.Version, rel.ZipName)
	if err := downloadAppZip(rel.ZipURL, zipPath, logf); err != nil {
		cleanup()
		fail(err)
		return
	}
	want, err := fetchChecksum(rel.SumsURL, rel.ZipName)
	if err != nil {
		cleanup()
		fail(err)
		return
	}
	got, err := fileSHA256(zipPath)
	if err != nil {
		cleanup()
		fail(err)
		return
	}
	if !strings.EqualFold(got, want) {
		cleanup()
		fail(fmt.Errorf("checksum mismatch for %s (want %s, got %s)", rel.ZipName, want, got))
		return
	}
	logf("checksum OK — extracting")
	extractDir := filepath.Join(tmp, "extract")
	if out, err := exec.Command("/usr/bin/ditto", "-x", "-k", zipPath, extractDir).CombinedOutput(); err != nil {
		cleanup()
		fail(fmt.Errorf("extract: %v: %s", err, strings.TrimSpace(string(out))))
		return
	}
	newBundle := filepath.Join(extractDir, "SplashManager.app")
	if _, err := os.Stat(filepath.Join(newBundle, "Contents", "MacOS", "SplashManager")); err != nil {
		cleanup()
		fail(fmt.Errorf("downloaded archive has no SplashManager.app: %v", err))
		return
	}
	scriptPath := filepath.Join(tmp, "swap-and-open.sh")
	if err := os.WriteFile(scriptPath, []byte(appSwapScript), 0o755); err != nil {
		cleanup()
		fail(err)
		return
	}
	logPath := filepath.Join(tmp, "swap.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		cleanup()
		fail(err)
		return
	}
	defer logFile.Close()
	logf("restarting into SplashManager %s — the app will close and reopen updated", rel.Version)
	cmd := exec.Command("/bin/sh", scriptPath, bundle, newBundle, tmp, strconv.Itoa(os.Getpid()))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		cleanup()
		fail(fmt.Errorf("launch swap helper: %v", err))
		return
	}
	// Front exit: the engine/router keep serving in the background and
	// the new instance reconnects. The helper waits for this PID.
	if _, err := a.ExitApp(false); err != nil {
		logf("update helper launched, but quitting failed: %v — quit the app manually to finish", err)
	}
}

// appSwapScript swaps the bundle once the old process is gone, then
// reopens it. If the new copy is not running a few seconds after
// launch, the backup is restored and reopened instead. Args:
// OLD_BUNDLE NEW_BUNDLE WORK_DIR OLD_PID.
const appSwapScript = `#!/bin/sh
set -u
OLD="$1"
NEW="$2"
WORK="$3"
PID="$4"
while kill -0 "$PID" 2>/dev/null; do sleep 0.2; done
BACKUP="${OLD}.backup-$$"
if ! mv "$OLD" "$BACKUP"; then
  rm -rf "$WORK"
  exit 1
fi
if ! cp -R "$NEW" "$OLD"; then
  mv "$BACKUP" "$OLD"
  open "$OLD"
  rm -rf "$WORK"
  exit 1
fi
open "$OLD"
sleep 3
if pgrep -f "$OLD/Contents/MacOS/SplashManager" >/dev/null 2>&1; then
  rm -rf "$BACKUP"
else
  rm -rf "$OLD"
  mv "$BACKUP" "$OLD"
  open "$OLD"
fi
rm -rf "$WORK"
`

// downloadAppZip streams url to dest, logging each 10% milestone.
func downloadAppZip(url, dest string, logf func(string, ...any)) error {
	resp, err := http.Get(url) //nolint:revive // fixed GitHub asset URL
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: %s", resp.Status)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 256*1024)
	var written, milestone int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if resp.ContentLength > 0 {
				pct := written * 100 / resp.ContentLength
				if pct/10 > milestone/10 {
					milestone = pct
					logf("downloading… %d%%", pct)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return f.Close()
}

// fetchChecksum reads a SHA256SUMS document and returns the hash for name.
func fetchChecksum(sumsURL, name string) (string, error) {
	resp, err := http.Get(sumsURL) //nolint:revive // fixed GitHub asset URL
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksums: %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == name {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("no checksum for %s in SHA256SUMS", name)
}
