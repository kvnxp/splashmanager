package splash

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"splashmanager/store"

	"github.com/egoist/mygo"
)

// Engine releases and managed installs live under the app data dir
// (~/splashmanager/engines), one folder per version plus a `current`
// symlink — the layout engine/install-m1-smart.sh installs.
var enginesRoot = func() string { return filepath.Join(store.DataDir(), "engines") }

// The release source, as in engine/install-m1-smart.sh (paperniuk/splash).
var (
	githubLatestURL = "https://api.github.com/repos/paperniuk/splash/releases/latest"
	archiveURLFor   = func(v string) string {
		return "https://github.com/paperniuk/splash/releases/download/" + v + "/splash-" + v + "-arm64-macos26.tar.gz"
	}
)

// InstalledEngine is one engine version under the engines root.
type InstalledEngine struct {
	Version string `json:"version"`
	Size    int64  `json:"size"`
	Current bool   `json:"current"`
}

var archiveNameRe = regexp.MustCompile(`^splash-(.+)-arm64-macos26\.tar\.gz$`)

// currentEngineVersion is the base name the current symlink points at.
func currentEngineVersion() string {
	ln, err := os.Readlink(filepath.Join(enginesRoot(), "current"))
	if err != nil {
		return ""
	}
	return filepath.Base(ln)
}

// LatestEngineVersion asks the release source for the newest tag (5 s
// budget, as the install script). Offline yields "" and an error.
func (a API) LatestEngineVersion() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubLatestURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("releases: HTTP %d", resp.StatusCode)
	}
	var r struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return "", err
	}
	return r.TagName, nil
}

// InstalledEngines lists the managed engine versions, newest first.
func (a API) InstalledEngines() []InstalledEngine {
	entries, err := os.ReadDir(enginesRoot())
	if err != nil {
		return nil
	}
	cur := currentEngineVersion()
	var out []InstalledEngine
	for _, e := range entries {
		if !e.IsDir() || strings.HasSuffix(e.Name(), ".partial") {
			continue
		}
		size, _ := dirSize(filepath.Join(enginesRoot(), e.Name()))
		out = append(out, InstalledEngine{Version: e.Name(), Size: size, Current: e.Name() == cur})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out
}

// installArchive extracts a release archive into the engines root, makes it
// current and returns the version.
func installArchive(archive, versionHint string) (string, error) {
	root := enginesRoot()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	version := versionHint
	if version == "" {
		if m := archiveNameRe.FindStringSubmatch(filepath.Base(archive)); m != nil {
			version = m[1]
		}
	}
	if version == "" {
		version = archiveVersion(archive)
	}
	if version == "" {
		version = fmt.Sprintf("unknown-%d", time.Now().Unix())
	}
	partial := filepath.Join(root, version+".partial")
	os.RemoveAll(partial)
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return "", err
	}
	if err := extractTarGz(archive, partial); err != nil {
		os.RemoveAll(partial)
		return "", err
	}
	quarantineOff(partial)
	final := filepath.Join(root, version)
	os.RemoveAll(final)
	if err := os.Rename(partial, final); err != nil {
		os.RemoveAll(partial)
		return "", err
	}
	cur := filepath.Join(root, "current")
	_ = os.Remove(cur)
	if err := os.Symlink(version, cur); err != nil {
		return "", err
	}
	return version, nil
}

// applyCurrentEngine points the app at the current managed engine
// (persists splash_path for future loads).
func (a API) applyCurrentEngine() error {
	bin := filepath.Join(enginesRoot(), "current", "engine", "splash")
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return nil
	}
	return pm.SetBinaryPath(bin)
}

// InstallEngineFromArchive installs a local release archive and makes it
// current.
func (a API) InstallEngineFromArchive(archive string) (string, error) {
	v, err := installArchive(archive, "")
	if err != nil {
		return "", err
	}
	if err := a.applyCurrentEngine(); err != nil {
		return v, err
	}
	return v, nil
}

// BrowseArchive opens the native file picker for a release archive and
// installs the picked one, returning its version.
func (a API) BrowseArchive() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:       "Install an engine from a local archive",
		ButtonLabel: "Install",
		Message:     "A splash-<version>-arm64-macos26.tar.gz release archive.",
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return a.InstallEngineFromArchive(paths[0])
}

// InstallEngineWeb starts the download-and-install of version ("" = latest)
// in the background, reporting progress through the log. EngineInstallStatus
// carries the phase; it ends in "installed …" or "failed …".
func (a API) InstallEngineWeb(version string) error {
	a.svc.engMu.Lock()
	if a.svc.engBusy {
		a.svc.engMu.Unlock()
		return fmt.Errorf("an engine install is already running")
	}
	a.svc.engBusy = true
	a.svc.engMsg = "starting"
	a.svc.engMu.Unlock()
	go a.installWeb(version)
	return nil
}

func (a API) installWeb(version string) {
	defer func() {
		a.svc.engMu.Lock()
		a.svc.engBusy = false
		a.svc.engMu.Unlock()
	}()
	set := func(s string) {
		a.svc.engMu.Lock()
		a.svc.engMsg = s
		a.svc.engMu.Unlock()
	}
	logf := func(s string) { a.svc.pushLog("engine", s) }
	fail := func(err error) { set("failed: " + err.Error()) }

	if version == "" {
		v, err := a.LatestEngineVersion()
		if err != nil {
			fail(fmt.Errorf("cannot check the latest version (offline?)"))
			return
		}
		version = v
	}
	set("downloading " + version)
	tmp, err := os.MkdirTemp("", "splash-engine-*")
	if err != nil {
		fail(err)
		return
	}
	defer os.RemoveAll(tmp)
	archive := filepath.Join(tmp, filepath.Base(archiveURLFor(version)))
	if err := downloadVerified(archiveURLFor(version), archive, logf); err != nil {
		fail(err)
		return
	}
	set("installing " + version)
	v, err := installArchive(archive, "")
	if err != nil {
		fail(err)
		return
	}
	if err := a.applyCurrentEngine(); err != nil {
		fail(err)
		return
	}
	set("installed " + v)
}

// EngineInstallStatus returns "" when idle, else the current or last install
// phase.
func (a API) EngineInstallStatus() string {
	a.svc.engMu.Lock()
	defer a.svc.engMu.Unlock()
	return a.svc.engMsg
}

// SetCurrentEngine makes version current and points the app at it.
func (a API) SetCurrentEngine(version string) error {
	dir := filepath.Join(enginesRoot(), version)
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("no such engine: %s", version)
	}
	cur := filepath.Join(enginesRoot(), "current")
	_ = os.Remove(cur)
	if err := os.Symlink(version, cur); err != nil {
		return err
	}
	return a.applyCurrentEngine()
}

// RemoveEngine deletes a managed engine version. Removing the current one
// switches the app to the newest remaining version, or unsets the engine
// ("no engine configured"; the next first run auto-installs) when it was
// the last one. It returns what the app runs after the remove ("" = nothing
// managed) — or "" silently when the removed one was not current.
func (a API) RemoveEngine(version string) (string, error) {
	root := enginesRoot()
	replacedBy := ""
	if version == currentEngineVersion() {
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if e.IsDir() && !strings.HasSuffix(e.Name(), ".partial") && e.Name() != version && e.Name() > replacedBy {
				replacedBy = e.Name()
			}
		}
		if replacedBy != "" {
			cur := filepath.Join(root, "current")
			_ = os.Remove(cur)
			if err := os.Symlink(replacedBy, cur); err != nil {
				return "", err
			}
			if err := a.applyCurrentEngine(); err != nil {
				return "", err
			}
		} else {
			_ = os.Remove(filepath.Join(root, "current")) // would dangle
			a.clearEngine()
		}
	}
	if err := os.RemoveAll(filepath.Join(root, version)); err != nil {
		return replacedBy, err
	}
	return replacedBy, nil
}

// clearEngine unsets the app's engine (the next first run auto-installs one).
func (a API) clearEngine() {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm != nil {
		_ = pm.SetBinaryPath("")
	}
}

// downloadVerified fetches url into dest and checks it against the sha256
// published at url+".sha256" (logged, not fatal, when none is published).
func downloadVerified(url, dest string, logf func(string)) error {
	var want string
	if resp, err := http.Get(url + ".sha256"); err == nil {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if f := strings.Fields(string(body)); len(f) > 0 {
			want = f[0]
		}
	}
	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("download failed: %s", url)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: %s (HTTP %d)", url, resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	h := sha256.New()
	mw := io.MultiWriter(f, h)
	total := resp.ContentLength
	var written int64
	lastBand := -1
	buf := make([]byte, 256*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := mw.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			written += int64(n)
			if total > 0 {
				pct := int(100 * written / total)
				if pct/10 > lastBand {
					lastBand = pct / 10
					logf(fmt.Sprintf("engine download %d%%", pct))
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if want != "" {
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			return fmt.Errorf("checksum mismatch (expected %s, got %s)", want, got)
		}
	} else {
		logf("no checksum published — installed without verification")
	}
	return nil
}

// extractTarGz unpacks archive into dest, dropping the first path component
// (release archives wrap everything in one top folder).
func extractTarGz(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := hdr.Name
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		}
		if name == "" {
			continue
		}
		if strings.Contains(name, "..") {
			return fmt.Errorf("unsafe path in archive: %s", hdr.Name)
		}
		target := filepath.Join(dest, name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(hdr.Mode).Perm())
			if err != nil {
				return err
			}
			_, cerr := io.Copy(out, tr)
			out.Close()
			if cerr != nil {
				return cerr
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		default:
			// hard links and specials: the archives carry none
		}
	}
}

// archiveVersion reads the version from the release.json inside the archive.
func archiveVersion(archive string) string {
	f, err := os.Open(archive)
	if err != nil {
		return ""
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return ""
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err != nil {
			return ""
		}
		if !strings.HasSuffix(hdr.Name, "release.json") {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, hdr.Size))
		if err != nil {
			return ""
		}
		var r struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(b, &r) == nil {
			return r.Version
		}
		return ""
	}
}

func dirSize(dir string) (int64, error) {
	var total int64
	err := filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

// quarantineOff strips the Gatekeeper quarantine from an installed engine.
func quarantineOff(dir string) {
	_ = exec.Command("xattr", "-dr", "com.apple.quarantine", dir).Run()
}
