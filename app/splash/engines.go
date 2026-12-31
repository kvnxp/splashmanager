package splash

import (
	"archive/tar"
	"archive/zip"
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
	"strconv"
	"strings"
	"time"

	"splashmanager/store"

	"github.com/egoist/mygo"
)

// Engine releases and managed installs live under the app data dir
// (~/splashmanager/engines), one folder per version plus a `current`
// symlink — the layout engine/install-m1-smart.sh installs. The mlx-serve
// engine keeps its own namespace under engines/mlx-serve/<version>.
var enginesRoot = func() string { return filepath.Join(store.DataDir(), "engines") }

// mlxServeEnginesRoot is the mlx-serve engine's managed namespace (the
// Splash runtime keeps the flat engines/<version> layout).
func mlxServeEnginesRoot() string { return filepath.Join(enginesRoot(), "mlx-serve") }

// The release sources. Splash splits by chip generation:
// paperniuk/splash is the M1/M2 port (versions like 1.9.1-m1), while
// official incoai/splash needs M3 or newer (plain 1.9.1 tags). Both
// publish the same splash-<v>-arm64-macos26.tar.gz layout, so only the
// repo base differs. mlx-serve keeps its own distribution
// (ddalcu/mlx-serve). The URL vars stay individually stubbable.
var (
	paperniukLatestURL     = "https://api.github.com/repos/paperniuk/splash/releases/latest"
	paperniukArchiveURLFor = func(v string) string {
		return "https://github.com/paperniuk/splash/releases/download/" + v + "/splash-" + v + "-arm64-macos26.tar.gz"
	}
	incoaiLatestURL     = "https://api.github.com/repos/incoai/splash/releases/latest"
	incoaiArchiveURLFor = func(v string) string {
		return "https://github.com/incoai/splash/releases/download/" + v + "/splash-" + v + "-arm64-macos26.tar.gz"
	}
	mlxServeLatestURL     = "https://api.github.com/repos/ddalcu/mlx-serve/releases/latest"
	mlxServeArchiveURLFor = func(v string) string {
		return "https://github.com/ddalcu/mlx-serve/releases/download/" + v + "/mlx-serve-bin-macos-arm64.tar.gz"
	}
	llamaCppReleasesURL = "https://api.github.com/repos/ggml-org/llama.cpp/releases"
)

// chipBrandString is the sysctl brand string the chip generation is
// parsed from (test-overridable, like the URL vars above).
var chipBrandString = func() string {
	out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var chipGenRe = regexp.MustCompile(`Apple M(\d+)`)

// chipGeneration is the Apple-silicon generation (1, 2, 3, …) of this
// Mac, or 0 when it cannot be determined.
func chipGeneration() int {
	m := chipGenRe.FindStringSubmatch(chipBrandString())
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// splashIsIncoai reports whether this Mac takes the official incoai
// Splash build (M3 or newer); M1/M2 and unknown chips take the
// paperniuk port.
func splashIsIncoai() bool { return chipGeneration() >= 3 }

// splashLatestURLFor and splashArchiveURLForRepo resolve one repo's
// ("incoai" / "paperniuk") Splash release URLs.
func splashLatestURLFor(repo string) string {
	if repo == "incoai" {
		return incoaiLatestURL
	}
	return paperniukLatestURL
}

func splashArchiveURLForRepo(repo, v string) string {
	if repo == "incoai" {
		return incoaiArchiveURLFor(v)
	}
	return paperniukArchiveURLFor(v)
}

// splashRepoLabel names a repo the way the UI shows it.
func splashRepoLabel(repo string) string {
	if repo == "incoai" {
		return "incoai/splash"
	}
	return "paperniuk/splash"
}

// splashEngineSourceKey is the launch-option key holding the user's
// Splash source override: "" (auto, follow the chip), "incoai" or
// "paperniuk".
const splashEngineSourceKey = "splash_engine_source"

// splashAutoRepo is the repo this chip dictates: incoai on M3+, the
// paperniuk port on M1/M2 (and when the chip is unknown).
func splashAutoRepo() string {
	if splashIsIncoai() {
		return "incoai"
	}
	return "paperniuk"
}

// splashOverrideRepo returns the persisted manual source override, or
// "" for auto.
func (a API) splashOverrideRepo() string {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return ""
	}
	opts, err := st.GetLaunchOptions()
	if err != nil {
		return ""
	}
	switch opts[splashEngineSourceKey] {
	case "incoai", "paperniuk":
		return opts[splashEngineSourceKey]
	}
	return ""
}

// splashRepo resolves the effective Splash repo: the manual override
// when set, otherwise the chip's auto source.
func (a API) splashRepo() string {
	if o := a.splashOverrideRepo(); o != "" {
		return o
	}
	return splashAutoRepo()
}

// SplashChipInfo describes this Mac's chip and which Splash source
// downloads will come from (Settings → Engine).
type SplashChipInfo struct {
	Brand      string `json:"brand"`
	Generation int    `json:"generation"`
	AutoSource string `json:"auto_source"`
	Source     string `json:"source"`
	Override   string `json:"override"`
}

// SplashChipInfo reports the chip and the effective Splash source.
func (a API) SplashChipInfo() (SplashChipInfo, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return SplashChipInfo{}, fmt.Errorf("store not ready")
	}
	auto := splashAutoRepo()
	override := a.splashOverrideRepo()
	effective := auto
	if override != "" {
		effective = override
	}
	return SplashChipInfo{
		Brand:      chipBrandString(),
		Generation: chipGeneration(),
		AutoSource: splashRepoLabel(auto),
		Source:     splashRepoLabel(effective),
		Override:   override,
	}, nil
}

// SetSplashEngineSource persists the manual Splash source override
// ("", "auto", "incoai" or "paperniuk") and returns the updated info.
func (a API) SetSplashEngineSource(source string) (SplashChipInfo, error) {
	if source == "auto" {
		source = ""
	}
	switch source {
	case "", "incoai", "paperniuk":
	default:
		return SplashChipInfo{}, fmt.Errorf("unknown Splash source %q", source)
	}
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return SplashChipInfo{}, fmt.Errorf("store not ready")
	}
	opts, err := st.GetLaunchOptions()
	if err != nil {
		return SplashChipInfo{}, err
	}
	if opts == nil {
		opts = map[string]string{}
	}
	opts[splashEngineSourceKey] = source
	if err := st.SetLaunchOptions(opts); err != nil {
		return SplashChipInfo{}, err
	}
	return a.SplashChipInfo()
}

// aneCalibrateOnceKey is the one-shot launch option behind the
// Settings → Engine “Calibrate ANE” button: --recalibrate-ane for
// the next Splash launch only, then cleared.
const aneCalibrateOnceKey = "ane_calibrate_once"

// darwinCacheDirFunc resolves macOS's per-user cache directory
// (getconf DARWIN_USER_CACHE_DIR — the /var/folders …/C/ tree, not
// ~/Library/Caches).
var darwinCacheDirFunc = func() string {
	if out, err := exec.Command("/usr/bin/getconf", "DARWIN_USER_CACHE_DIR").Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	if d, err := os.UserCacheDir(); err == nil {
		return d
	}
	return ""
}

// AneCalibrationInfo summarizes the engine's remembered ANE FFN
// splits (Settings → Engine).
type AneCalibrationInfo struct {
	Calibrated bool   `json:"calibrated"`
	LastAt     string `json:"last_at"`
	Records    int    `json:"records"`
	Pending    bool   `json:"pending"`
	Dir        string `json:"dir"`
}

// AneCalibrationInfo scans splash-ane/remembered-* records: the
// newest record's mtime is the last calibration.
func (a API) AneCalibrationInfo() (AneCalibrationInfo, error) {
	info := AneCalibrationInfo{}
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st != nil {
		if opts, err := st.GetLaunchOptions(); err == nil {
			info.Pending = opts[aneCalibrateOnceKey] == "1"
		}
	}
	dir := filepath.Join(darwinCacheDirFunc(), "splash-ane")
	info.Dir = dir
	entries, _ := filepath.Glob(filepath.Join(dir, "remembered-*"))
	info.Records = len(entries)
	var newest time.Time
	for _, e := range entries {
		if fi, err := os.Stat(e); err == nil && fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
	}
	if info.Records > 0 && !newest.IsZero() {
		info.Calibrated = true
		info.LastAt = newest.Format(time.RFC3339)
	}
	return info, nil
}

// CalibrateAne queues a one-shot ANE recalibration for the next
// Splash launch and reloads the serving model, when one is loaded,
// so the calibration happens now.
func (a API) CalibrateAne() (AneCalibrationInfo, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if st == nil {
		return AneCalibrationInfo{}, fmt.Errorf("store not ready")
	}
	opts, err := st.GetLaunchOptions()
	if err != nil {
		return AneCalibrationInfo{}, err
	}
	if opts == nil {
		opts = map[string]string{}
	}
	if opts["ane"] == "off" {
		return AneCalibrationInfo{}, fmt.Errorf("Neural Engine is disabled in launch options")
	}
	opts[aneCalibrateOnceKey] = "1"
	if err := st.SetLaunchOptions(opts); err != nil {
		return AneCalibrationInfo{}, err
	}
	if pm != nil {
		if serving := pm.Serving(); serving != "" {
			go func() {
				_ = pm.UnloadModel()
				_ = pm.LoadModel(serving)
			}()
		}
	}
	return a.AneCalibrationInfo()
}

// InstalledEngine is one engine version under the engines root.
type InstalledEngine struct {
	Kind    EngineKind `json:"kind"`
	Version string     `json:"version"`
	Size    int64      `json:"size"`
	Current bool       `json:"current"`
	// InstalledAt is when this version was installed (unix seconds):
	// recorded at install time in the store, falling back to the
	// installed dir's mtime for installs the app did not perform
	// (e.g. the shell installer). 0 = unknown.
	InstalledAt int64 `json:"installed_at"`
}

// CustomLlamaRunner is a user-imported llama.cpp build. ID is stable and
// Tag is the human-readable label shown in model properties.
type CustomLlamaRunner struct {
	ID            string `json:"id"`
	Tag           string `json:"tag"`
	SourceName    string `json:"source_name"`
	SourcePath    string `json:"source_path"`
	InstalledPath string `json:"installed_path"`
	Version       string `json:"version"`
	Size          int64  `json:"size"`
	CreatedAt     int64  `json:"created_at"`
	Current       bool   `json:"current"`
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

// mlxServeBin returns the managed mlx-serve binary for the current version
// (engines/mlx-serve/current/mlx-serve), "" when mlx-serve is not installed.
func mlxServeBin() string {
	v := currentMLXServeVersion()
	if v == "" {
		return ""
	}
	return filepath.Join(mlxServeEnginesRoot(), v, "mlx-serve")
}

// currentMLXServeVersion is the mlx-serve version the current symlink points
// at (the mlx-serve namespace lives under engines/mlx-serve).
func currentMLXServeVersion() string {
	ln, err := os.Readlink(filepath.Join(mlxServeEnginesRoot(), "current"))
	if err != nil {
		return ""
	}
	return filepath.Base(ln)
}

// LatestEngineVersion asks the release source for the newest tag (5 s
// budget, as the install script). Offline yields "" and an error.
func (a API) LatestEngineVersion() (string, error) {
	return a.LatestEngineVersionFor(EngineSplash)
}

// LatestEngineVersionFor asks one engine kind's release source for the
// newest tag (5 s budget, as the install script). Offline yields "" and an
// error.
func (a API) LatestEngineVersionFor(kind EngineKind) (string, error) {
	url := a.latestEngineVersionURL(kind)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		a.setEngineReleaseError(kind, err)
		return "", err
	}
	req.Header.Set("User-Agent", "SplashManager")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.setEngineReleaseError(kind, err)
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("release check %s: HTTP %d", url, resp.StatusCode)
		a.setEngineReleaseError(kind, err)
		return "", err
	}
	var r struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		a.setEngineReleaseError(kind, err)
		return "", err
	}
	a.setEngineReleaseError(kind, nil)
	return r.TagName, nil
}

// latestEngineVersionURL names one engine kind's release source.
func (a API) latestEngineVersionURL(kind EngineKind) string {
	switch kind {
	case EngineMLXServe:
		return mlxServeLatestURL
	case EngineLlamaCpp:
		return llamaCppReleasesURL
	}
	return splashLatestURLFor(a.splashRepo())
}

// llamaCppArchiveURLFor resolves the macos-arm64 release asset download URL
// for one llama.cpp tag via the release API.
func llamaCppArchiveURLFor(version string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, llamaCppReleasesURL+"/tags/"+version, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("llama.cpp release %s: HTTP %d", version, resp.StatusCode)
	}
	var rel struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&rel); err != nil {
		return "", err
	}
	for _, a := range rel.Assets {
		if strings.Contains(a.Name, "macos-arm64") && strings.HasSuffix(a.Name, ".tar.gz") {
			return a.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("llama.cpp release %s: no macos-arm64 asset", version)
}

// LatestLlamaCppVersion walks the llama.cpp releases (newest first) and
// returns the newest tag that ships a macos-arm64 binary — releases/latest
// (a plain version tag) carries no binaries. API-bound for the UI.
func (a API) LatestLlamaCppVersion() (string, error) {
	v, err := latestLlamaCppVersion()
	if err != nil {
		a.setEngineReleaseError(EngineLlamaCpp, err)
		return "", err
	}
	a.setEngineReleaseError(EngineLlamaCpp, nil)
	return v, nil
}

func engineReleaseErrorKey(kind EngineKind) string {
	return "engine_release_error:" + string(kind)
}

func (a API) setEngineReleaseError(kind EngineKind, err error) {
	st, storeErr := a.store()
	if storeErr != nil {
		return
	}
	if err == nil {
		_ = st.SetSetting(engineReleaseErrorKey(kind), "")
		a.svc.pushLog("app", "release check succeeded: "+string(kind))
		return
	}
	_ = st.SetSetting(engineReleaseErrorKey(kind), err.Error())
	a.svc.pushLog("app", "release check failed ("+string(kind)+"): "+err.Error())
}

func engineInstalledAtKey(kind EngineKind, version string) string {
	return "engine_installed_at:" + string(kind) + ":" + version
}

// recordEngineInstalledAt stamps one installed version with the current
// time in the store; InstalledEnginesFor reads it back. Best-effort: a
// missing store just leaves the dir-mtime fallback in effect.
func (a API) recordEngineInstalledAt(kind EngineKind, version string) {
	st, err := a.store()
	if err != nil {
		return
	}
	_ = st.SetSetting(engineInstalledAtKey(kind, version), fmt.Sprint(time.Now().Unix()))
}

// engineInstalledAt returns the recorded install time of one version,
// or 0 when none was recorded (legacy or shell-script installs).
func (a API) engineInstalledAt(kind EngineKind, version string) int64 {
	st, err := a.store()
	if err != nil {
		return 0
	}
	v, err := st.GetSetting(engineInstalledAtKey(kind, version))
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

// EngineReleaseErrorFor returns the exact last release-source error.
func (a API) EngineReleaseErrorFor(kind EngineKind) string {
	st, err := a.store()
	if err != nil {
		return ""
	}
	v, err := st.GetSetting(engineReleaseErrorKey(kind))
	if err != nil {
		return ""
	}
	return v
}

// latestLlamaCppVersion is the implementation (see above).
func latestLlamaCppVersion() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, llamaCppReleasesURL+"?per_page=15", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "SplashManager")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("releases: HTTP %d", resp.StatusCode)
	}
	var rels []struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&rels); err != nil {
		return "", err
	}
	for _, rel := range rels {
		for _, a := range rel.Assets {
			if strings.Contains(a.Name, "macos-arm64") && strings.HasSuffix(a.Name, ".tar.gz") {
				return rel.TagName, nil
			}
		}
	}
	return "", fmt.Errorf("no macos-arm64 release asset found")
}

// InstalledEngines lists the managed Splash engine versions, newest first.
func (a API) InstalledEngines() []InstalledEngine {
	return a.InstalledEnginesFor(EngineSplash)
}

// InstalledEnginesFor lists the managed engine versions of one kind,
// newest first.
func (a API) InstalledEnginesFor(kind EngineKind) []InstalledEngine {
	entries, err := os.ReadDir(enginesRootFor(kind))
	if err != nil {
		return []InstalledEngine{}
	}
	cur := currentEngineVersionFor(kind)
	out := []InstalledEngine{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasSuffix(e.Name(), ".partial") || isEngineNamespace(e.Name(), kind) {
			continue
		}
		if kind == EngineLlamaCpp && e.Name() == "custom" {
			continue
		}
		dir := filepath.Join(enginesRootFor(kind), e.Name())
		size, _ := dirSize(dir)
		installedAt := a.engineInstalledAt(kind, e.Name())
		if installedAt == 0 {
			// no record (legacy or shell-script install): the dir's
			// mtime is the best available install-time signal — Go
			// extracts discard tar times, so it lands at extract time
			if fi, err := e.Info(); err == nil {
				installedAt = fi.ModTime().Unix()
			}
		}
		out = append(out, InstalledEngine{Kind: kind, Version: e.Name(), Size: size, Current: e.Name() == cur, InstalledAt: installedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version > out[j].Version })
	return out
}

// kindNamespace returns the engines-root child directory that holds one
// engine kind's versions, or "" for the flat per-version layout (Splash).
func kindNamespace(kind EngineKind) string {
	switch kind {
	case EngineMLXServe:
		return "mlx-serve"
	case EngineLlamaCpp:
		return "llama-cpp"
	}
	return ""
}

// enginesRootFor is one engine kind's managed install root.
func enginesRootFor(kind EngineKind) string {
	root := enginesRoot()
	if ns := kindNamespace(kind); ns != "" {
		return filepath.Join(root, ns)
	}
	return root
}

// isEngineNamespace reports whether name is the install-root child of some
// engine kind rather than a bare version dir (the flat Splash listing skips
// the kinds that keep their versions in a namespace).
func isEngineNamespace(name string, except EngineKind) bool {
	for _, k := range EngineKinds() {
		if k == except {
			continue
		}
		if kindNamespace(k) == name {
			return true
		}
	}
	return false
}

// currentEngineVersionFor is the kind's current-version symlink base name.
func currentEngineVersionFor(kind EngineKind) string {
	switch kind {
	case EngineMLXServe:
		return currentMLXServeVersion()
	case EngineLlamaCpp:
		return currentLlamaCppVersion()
	}
	return currentEngineVersion()
}

// currentLlamaCppVersion is the llama.cpp version the current symlink points
// at (the llama.cpp namespace lives under engines/llama-cpp).
func currentLlamaCppVersion() string {
	ln, err := os.Readlink(filepath.Join(llamaCppEnginesRoot(), "current"))
	if err != nil {
		return ""
	}
	return filepath.Base(ln)
}

// llamaCppEnginesRoot is the llama.cpp engine's managed namespace.
func llamaCppEnginesRoot() string { return filepath.Join(enginesRoot(), "llama-cpp") }

const customLlamaRunnersSetting = "custom_llama_runners"

func customLlamaRunnersRoot() string {
	return filepath.Join(llamaCppEnginesRoot(), "custom")
}

// CustomLlamaRunners returns user-imported llama.cpp builds.
func (a API) CustomLlamaRunners() []CustomLlamaRunner {
	st, err := a.store()
	if err != nil {
		return []CustomLlamaRunner{}
	}
	raw, err := st.GetSetting(customLlamaRunnersSetting)
	if err != nil || raw == "" {
		return []CustomLlamaRunner{}
	}
	runners := []CustomLlamaRunner{}
	if json.Unmarshal([]byte(raw), &runners) != nil {
		return []CustomLlamaRunner{}
	}
	if runners == nil {
		runners = []CustomLlamaRunner{}
	}
	defaultID := st.LlamaRunner()
	for i := range runners {
		runners[i].Current = runners[i].ID == defaultID
		if fi, err := os.Stat(runners[i].InstalledPath); err == nil {
			if fi.IsDir() {
				runners[i].Size, _ = dirSize(runners[i].InstalledPath)
			} else if runners[i].Size <= 0 {
				runners[i].Size = fiSize(fi)
			}
		}
	}
	return runners
}

func fiSize(fi os.FileInfo) int64 {
	if fi == nil {
		return 0
	}
	return fi.Size()
}

func (a API) saveCustomLlamaRunners(runners []CustomLlamaRunner) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(runners)
	if err != nil {
		return err
	}
	return st.SetSetting(customLlamaRunnersSetting, string(raw))
}

// BrowseCustomLlamaRunner opens a native file picker for tar.gz, zip, or
// standalone llama-server executables.
func (a API) BrowseCustomLlamaRunner() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:       "Choose a custom llama.cpp runner",
		ButtonLabel: "Choose",
		Message:     "Choose a llama.cpp macOS archive (.tar.gz or .zip) or a llama-server executable.",
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// AddCustomLlamaRunner imports a custom llama.cpp build and registers it.
func (a API) AddCustomLlamaRunner(tag, source string) (CustomLlamaRunner, error) {
	tag = strings.TrimSpace(tag)
	a.svc.pushLog("app", "custom llama.cpp runner import: "+tag+" <- "+source)
	if tag == "" {
		return CustomLlamaRunner{}, fmt.Errorf("tag is required")
	}
	if strings.TrimSpace(source) == "" {
		return CustomLlamaRunner{}, fmt.Errorf("source file is required")
	}

	runners := a.CustomLlamaRunners()
	for _, r := range runners {
		if strings.EqualFold(r.Tag, tag) {
			return CustomLlamaRunner{}, fmt.Errorf("a custom runner with tag %q already exists", tag)
		}
	}

	slug := strings.ToLower(tag)
	slug = regexp.MustCompile(`[^a-z0-9._-]+`).ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-.")
	if slug == "" {
		slug = "runner"
	}
	id := fmt.Sprintf("%s-%d", slug, time.Now().UnixNano())
	dest := filepath.Join(customLlamaRunnersRoot(), id)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return CustomLlamaRunner{}, err
	}

	lower := strings.ToLower(source)
	var bin string
	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		if err := extractTarGz(source, dest); err != nil {
			os.RemoveAll(dest)
			return CustomLlamaRunner{}, fmt.Errorf("invalid tar.gz archive: %w", err)
		}
		bin = findLlamaServer(dest)
	case strings.HasSuffix(lower, ".zip"):
		if err := extractZip(source, dest); err != nil {
			os.RemoveAll(dest)
			return CustomLlamaRunner{}, fmt.Errorf("invalid zip archive: %w", err)
		}
		bin = findLlamaServer(dest)
	default:
		fi, err := os.Stat(source)
		if err != nil || fi.IsDir() {
			os.RemoveAll(dest)
			return CustomLlamaRunner{}, fmt.Errorf("source is not a file")
		}
		bin = filepath.Join(dest, "llama-server")
		in, err := os.Open(source)
		if err != nil {
			os.RemoveAll(dest)
			return CustomLlamaRunner{}, err
		}
		out, err := os.OpenFile(bin, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			in.Close()
			os.RemoveAll(dest)
			return CustomLlamaRunner{}, err
		}
		_, copyErr := io.Copy(out, in)
		in.Close()
		closeErr := out.Close()
		if copyErr != nil || closeErr != nil {
			os.RemoveAll(dest)
			return CustomLlamaRunner{}, fmt.Errorf("could not import executable")
		}
	}
	if bin == "" {
		os.RemoveAll(dest)
		return CustomLlamaRunner{}, fmt.Errorf("archive does not contain llama-server")
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		os.RemoveAll(dest)
		return CustomLlamaRunner{}, err
	}
	quarantineOff(dest)

	version := probeLlamaCppVersion(bin)
	if version == "" {
		version = inferLlamaRunnerVersion(filepath.Base(source))
	}
	size, _ := dirSize(dest)
	runner := CustomLlamaRunner{
		ID: id, Tag: tag, SourceName: filepath.Base(source), SourcePath: source,
		InstalledPath: bin, Version: version, Size: size, CreatedAt: time.Now().Unix(),
	}
	runners = append(runners, runner)
	if err := a.saveCustomLlamaRunners(runners); err != nil {
		os.RemoveAll(dest)
		return CustomLlamaRunner{}, err
	}
	a.svc.pushLog("app", fmt.Sprintf("custom llama.cpp runner imported: %s (%s)", tag, version))
	return runner, nil
}

func extractZip(source, dest string) error {
	zr, err := zip.OpenReader(source)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		name := f.Name
		if i := strings.IndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		}
		if name == "" {
			continue
		}
		if strings.Contains(name, "..") {
			return fmt.Errorf("unsafe path in zip: %s", f.Name)
		}
		target := filepath.Join(dest, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, f.Mode().Perm())
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
	}
	return nil
}

func findLlamaServer(root string) string {
	var found string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if info.Name() == "llama-server" {
			found = path
		}
		return nil
	})
	return found
}

func probeLlamaCppVersion(bin string) string {
	cmd := exec.Command(bin, "--version")
	cmd.Env = append(os.Environ(), "LLAMA_LOG_COLORS=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return ""
	}
	fields := strings.Fields(text)
	for i, f := range fields {
		if strings.EqualFold(f, "version") && i+1 < len(fields) {
			return strings.Trim(fields[i+1], ",")
		}
	}
	if len(fields) > 0 {
		return fields[0]
	}
	return ""
}

func inferLlamaRunnerVersion(name string) string {
	re := regexp.MustCompile(`(?i)b([0-9]+)(?:-[0-9a-f]+)?`)
	if m := re.FindStringSubmatch(name); len(m) > 1 {
		return "build " + m[1]
	}
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.TrimSuffix(name, ".tar")
	return name
}

func customLlamaRunnerBin(st *store.Store, id string) string {
	if st == nil || id == "" {
		return ""
	}
	raw, err := st.GetSetting(customLlamaRunnersSetting)
	if err != nil || raw == "" {
		return ""
	}
	var runners []CustomLlamaRunner
	if json.Unmarshal([]byte(raw), &runners) != nil {
		return ""
	}
	for _, r := range runners {
		if r.ID == id {
			if fi, err := os.Stat(r.InstalledPath); err == nil && !fi.IsDir() {
				return r.InstalledPath
			}
		}
	}
	return ""
}

// llamaCppBin returns the managed llama-server binary for the current
// version, "" when llama.cpp is not installed.
func llamaCppBin() string {
	v := currentLlamaCppVersion()
	if v == "" {
		return ""
	}
	return filepath.Join(llamaCppEnginesRoot(), v, "llama-server")
}

// installArchive extracts a release archive into the engines root, makes it
// current and returns the version.
func installArchive(archive, versionHint string) (string, error) {
	return installArchiveIn(archive, versionHint, enginesRoot(), nil)
}

// installArchiveIn extracts a release archive into one engine kind's root,
// makes it current and returns the version. The version comes from the hint,
// the archive filename, release.json inside the archive, or — last resort —
// the probe callback running the extracted engine binary itself (mlx-serve
// prints its version with --version).
func installArchiveIn(archive, versionHint, root string, probe func(dir string) string) (string, error) {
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
	staging := filepath.Join(root, fmt.Sprintf("staging-%d", time.Now().UnixNano()))
	os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", err
	}
	if err := extractTarGz(archive, staging); err != nil {
		os.RemoveAll(staging)
		return "", err
	}
	quarantineOff(staging)
	if version == "" && probe != nil {
		version = probe(staging)
	}
	if version == "" {
		version = fmt.Sprintf("unknown-%d", time.Now().Unix())
	}
	final := filepath.Join(root, version)
	os.RemoveAll(final)
	if err := os.Rename(staging, final); err != nil {
		os.RemoveAll(staging)
		return "", err
	}
	cur := filepath.Join(root, "current")
	_ = os.Remove(cur)
	if err := os.Symlink(version, cur); err != nil {
		return "", err
	}
	return version, nil
}

// probeMLXServeVersion runs an extracted mlx-serve binary with --version and
// returns the version token from its output (docs/mlx-serve.md: it prints
// the version and exits). Empty when the binary is missing or errors.
func probeMLXServeVersion(dir string) string {
	bin := filepath.Join(dir, "mlx-serve")
	if fi, err := os.Stat(bin); err != nil || fi.IsDir() {
		return ""
	}
	// the binary loads its dylibs from <dir>/lib (docs/mlx-serve.md)
	cmd := exec.Command(bin, "--version")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "DYLD_LIBRARY_PATH="+filepath.Join(dir, "lib"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	for _, f := range strings.Fields(string(out)) {
		if strings.ContainsAny(f, "0123456789") {
			return f
		}
	}
	return ""
}

// applyCurrentEngine points the app at the current managed Splash engine
// (persists splash_path for future loads).
func (a API) applyCurrentEngine() error {
	bin := filepath.Join(enginesRoot(), "current", "engine", "splash")
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return fmt.Errorf("process manager not initialized")
	}
	return pm.SetBinaryPath(bin)
}

// applyCurrentMLXServe points the app at the current managed mlx-serve
// binary (persists splash_path for future loads).
func (a API) applyCurrentMLXServe() error {
	bin := filepath.Join(mlxServeEnginesRoot(), "current", "mlx-serve")
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return fmt.Errorf("process manager not initialized")
	}
	return pm.SetBinaryPath(bin)
}

// applyCurrentLlamaCpp points the app at the current managed llama-server
// binary (persists splash_path for future loads).
func (a API) applyCurrentLlamaCpp() error {
	bin := filepath.Join(llamaCppEnginesRoot(), "current", "llama-server")
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm == nil {
		return fmt.Errorf("process manager not initialized")
	}
	return pm.SetBinaryPath(bin)
}

// InstallEngineFromArchive installs a local release archive and makes it
// current.
func (a API) InstallEngineFromArchive(archive string) (string, error) {
	return a.InstallEngineFromArchiveFor(EngineSplash, archive)
}

// InstallEngineFromArchiveFor installs one engine kind's local release
// archive and makes it current.
func (a API) InstallEngineFromArchiveFor(kind EngineKind, archive string) (string, error) {
	// local archive installs have no release tag — let mlx-serve report its
	// own version from the extracted binary (splash archives carry release.json)
	var probe func(string) string
	if kind == EngineMLXServe {
		probe = probeMLXServeVersion
	}
	v, err := installArchiveIn(archive, "", enginesRootFor(kind), probe)
	if err != nil {
		return "", err
	}
	a.recordEngineInstalledAt(kind, v)
	if kind == EngineMLXServe {
		if err := a.applyCurrentMLXServe(); err != nil {
			return v, err
		}
		return v, nil
	}
	if kind == EngineLlamaCpp {
		if err := a.applyCurrentLlamaCpp(); err != nil {
			return v, err
		}
		return v, nil
	}
	if err := a.applyCurrentEngine(); err != nil {
		return v, err
	}
	return v, nil
}

// BrowseArchive opens the native file picker for a Splash release archive
// and installs the picked one, returning its version.
func (a API) BrowseArchive() (string, error) {
	return a.browseEngineArchive(EngineSplash)
}

// BrowseEngineArchive opens the native file picker for one engine kind's
// release archive and installs the picked one, returning its version.
func (a API) BrowseEngineArchive(kind EngineKind) (string, error) {
	return a.browseEngineArchive(kind)
}

func (a API) browseEngineArchive(kind EngineKind) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:       "Install an engine from a local archive",
		ButtonLabel: "Install",
		Message:     engineArchiveMessage(kind),
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return a.InstallEngineFromArchiveFor(kind, paths[0])
}

// engineArchiveMessage names the release archive one engine kind ships.
func engineArchiveMessage(kind EngineKind) string {
	if kind == EngineMLXServe {
		return "A mlx-serve-bin-macos-arm64.tar.gz release archive."
	}
	return "A splash-<version>-arm64-macos26.tar.gz release archive."
}

// InstallEngineWeb starts the download-and-install of version ("" = latest)
// in the background, reporting progress through the log. EngineInstallStatus
// carries the phase; it ends in "installed …" or "failed …".
func (a API) InstallEngineWeb(version string) error {
	return a.InstallEngineWebFor(EngineSplash, version)
}

// InstallEngineWebFor starts the download-and-install of one engine kind's
// version ("" = latest) in the background, reporting progress through the
// log. EngineInstallStatusFor carries the phase; it ends in
// "installed …" or "failed …".
func (a API) InstallEngineWebFor(kind EngineKind, version string) error {
	a.svc.engMu.Lock()
	if a.svc.engBusy[kind] {
		a.svc.engMu.Unlock()
		return fmt.Errorf("an engine install is already running")
	}
	a.svc.engBusy[kind] = true
	a.svc.engMsg[kind] = "starting"
	a.svc.engMu.Unlock()
	go a.installWebFor(kind, version)
	return nil
}

func (a API) installWebFor(kind EngineKind, version string) {
	kindLabel := string(kind)
	defer func() {
		a.svc.engMu.Lock()
		a.svc.engBusy[kind] = false
		a.svc.engProgress[kind] = 0
		a.svc.engCancel[kind] = false
		a.svc.engMu.Unlock()
	}()
	set := func(s string) {
		a.svc.engMu.Lock()
		a.svc.engMsg[kind] = s
		a.svc.engMu.Unlock()
		a.svc.pushLog("engine", kindLabel+": "+s)
	}
	logf := func(s string) { a.svc.pushLog("engine", kindLabel+": "+s) }
	prog := func(pct int) {
		a.svc.engMu.Lock()
		a.svc.engProgress[kind] = pct
		a.svc.engMu.Unlock()
	}
	fail := func(err error) {
		set("failed: " + err.Error())
		a.svc.pushLog("engine", kindLabel+": failed: "+err.Error())
	}

	// reset state
	a.svc.engMu.Lock()
	a.svc.engProgress[kind] = 0
	a.svc.engCancel[kind] = false
	a.svc.engMu.Unlock()

	if version == "" {
		var v string
		var err error
		switch kind {
		case EngineMLXServe:
			v, err = a.LatestEngineVersionFor(kind)
		case EngineLlamaCpp:
			v, err = a.LatestLlamaCppVersion()
		default:
			v, err = a.LatestEngineVersionFor(EngineSplash)
		}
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
	var archive, dlURL string
	switch kind {
	case EngineMLXServe:
		dlURL = mlxServeArchiveURLFor(version)
		archive = filepath.Join(tmp, filepath.Base(dlURL))
	case EngineLlamaCpp:
		// the asset name embeds the tag (llama-b12900-…); resolved via the
		// release API — a plain pattern guess would 404 on renamed assets
		u, err := llamaCppArchiveURLFor(version)
		if err != nil {
			fail(err)
			return
		}
		dlURL = u
		archive = filepath.Join(tmp, filepath.Base(u))
	default:
		dlURL = splashArchiveURLForRepo(a.splashRepo(), version)
		archive = filepath.Join(tmp, filepath.Base(dlURL))
	}
	cancel := func() bool {
		a.svc.engMu.Lock()
		c := a.svc.engCancel[kind]
		a.svc.engMu.Unlock()
		if c {
			a.svc.pushLog("engine", kindLabel+": cancellation requested")
		}
		return c
	}
	if err := downloadVerified(dlURL, archive, logf, prog, cancel); err != nil {
		fail(err)
		return
	}
	set("installing " + version)
	// the web install already resolved the release tag — pass it as the
	// version hint so archives without an embedded version (mlx-serve's
	// fixed-name mlx-serve-bin-macos-arm64.tar.gz) land in a named folder
	// instead of "unknown-<timestamp>".
	v, err := installArchiveIn(archive, version, enginesRootFor(kind), nil)
	if err != nil {
		fail(err)
		return
	}
	a.recordEngineInstalledAt(kind, v)
	if kind == EngineMLXServe {
		if err := a.applyCurrentMLXServe(); err != nil {
			fail(err)
			return
		}
	} else if err := a.applyCurrentEngine(); err != nil {
		fail(err)
		return
	}
	set("installed " + v)
}

// EngineInstallStatus returns "" when idle, else the current or last install
// phase.
func (a API) EngineInstallStatus() string {
	return a.EngineInstallStatusFor(EngineSplash)
}

// EngineInstallStatusFor returns "" when idle, else the current or last
// install phase of one engine kind.
func (a API) EngineInstallStatusFor(kind EngineKind) string {
	a.svc.engMu.Lock()
	defer a.svc.engMu.Unlock()
	return a.svc.engMsg[kind]
}

// EngineInstallProgressFor returns the current download progress (0-100)
// for one engine kind.
func (a API) EngineInstallProgressFor(kind EngineKind) int {
	a.svc.engMu.Lock()
	defer a.svc.engMu.Unlock()
	return a.svc.engProgress[kind]
}

// CancelEngineInstallFor requests cancellation of an in-flight install for
// one engine kind.
func (a API) CancelEngineInstallFor(kind EngineKind) error {
	a.svc.engMu.Lock()
	if !a.svc.engBusy[kind] {
		a.svc.engMu.Unlock()
		return fmt.Errorf("no install in progress")
	}
	a.svc.engCancel[kind] = true
	a.svc.engMu.Unlock()
	return nil
}

// SetCurrentEngine makes version current and points the app at it.
func (a API) SetCurrentEngine(version string) error {
	return a.SetEngineVersion(EngineSplash, version)
}

// SetEngineVersion makes one engine kind's version current and points the
// app at it.
func (a API) SetEngineVersion(kind EngineKind, version string) error {
	root := enginesRootFor(kind)
	dir := filepath.Join(root, version)
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("no such engine: %s", version)
	}
	cur := filepath.Join(root, "current")
	_ = os.Remove(cur)
	if err := os.Symlink(version, cur); err != nil {
		return err
	}
	if kind == EngineMLXServe {
		return a.applyCurrentMLXServe()
	}
	if kind == EngineLlamaCpp {
		return a.applyCurrentLlamaCpp()
	}
	return a.applyCurrentEngine()
}

// RemoveEngine deletes a managed Splash engine version. Removing the current
// one switches the app to the newest remaining version, or unsets the engine
// ("no engine configured"; the next first run auto-installs) when it was
// the last one. It returns what the app runs after the remove ("" = nothing
// managed) — or "" silently when the removed one was not current.
func (a API) RemoveEngine(version string) (string, error) {
	return a.RemoveEngineVersion(EngineSplash, version)
}

// RemoveEngineVersion deletes one engine kind's managed version. Removing
// the current one switches the app to the newest remaining version, or
// unsets the engine ("no engine configured"; the next first run auto-installs)
// when it was the last one. It returns what the app runs after the remove
// ("" = nothing managed) — or "" silently when the removed one was not
// current.
func (a API) RemoveEngineVersion(kind EngineKind, version string) (string, error) {
	root := enginesRootFor(kind)
	replacedBy := ""
	if version == currentEngineVersionFor(kind) {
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
			if kind == EngineMLXServe {
				if err := a.applyCurrentMLXServe(); err != nil {
					return "", err
				}
			} else if err := a.applyCurrentEngine(); err != nil {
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
	if st, err := a.store(); err == nil {
		_ = st.SetSetting(engineInstalledAtKey(kind, version), "")
	}
	// clear the install status message so the UI doesn't show a stale
	// "installed X.Y" badge after the version is gone.
	a.svc.engMu.Lock()
	a.svc.engMsg[kind] = ""
	a.svc.engProgress[kind] = 0
	a.svc.engMu.Unlock()
	return replacedBy, nil
}

// SetCustomLlamaRunner makes a custom runner the general llama.cpp default.
func (a API) SetCustomLlamaRunner(id string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	if id == "" {
		return st.SetLlamaRunner("")
	}
	found := false
	for _, r := range a.CustomLlamaRunners() {
		if r.ID == id {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("no such custom llama.cpp runner")
	}
	if err := st.SetLlamaRunner(id); err != nil {
		return err
	}
	a.svc.pushLog("app", "custom llama.cpp runner set as default: "+id)
	return nil
}

// RemoveCustomLlamaRunner deletes a custom runner and clears overrides that
// select it.
func (a API) RemoveCustomLlamaRunner(id string) error {
	runners := a.CustomLlamaRunners()
	var kept []CustomLlamaRunner
	var removed *CustomLlamaRunner
	for i := range runners {
		if runners[i].ID == id {
			removed = &runners[i]
			continue
		}
		kept = append(kept, runners[i])
	}
	if removed == nil {
		return fmt.Errorf("no such custom llama.cpp runner")
	}
	if err := a.saveCustomLlamaRunners(kept); err != nil {
		return err
	}
	st, err := a.store()
	if err == nil {
		if st.LlamaRunner() == id {
			_ = st.SetLlamaRunner("")
		}
		if overrides, err := st.AllOverrides(); err == nil {
			for _, o := range overrides {
				runnerID, _ := o.Flags[store.OverrideLlamaRunner].(string)
				if runnerID == id {
					delete(o.Flags, store.OverrideLlamaRunner)
					_ = st.SetOverride(o)
				}
			}
		}
	}
	err = os.RemoveAll(filepath.Join(customLlamaRunnersRoot(), id))
	if err == nil {
		a.svc.pushLog("app", "custom llama.cpp runner removed: "+removed.Tag)
	}
	return err
}

// CustomLlamaRunnerPath resolves a runner ID to its llama-server executable.
func (a API) CustomLlamaRunnerPath(id string) (string, error) {
	for _, r := range a.CustomLlamaRunners() {
		if r.ID == id {
			if fi, err := os.Stat(r.InstalledPath); err == nil && !fi.IsDir() {
				return r.InstalledPath, nil
			}
			return "", fmt.Errorf("custom llama.cpp runner %q is missing", r.Tag)
		}
	}
	return "", fmt.Errorf("no such custom llama.cpp runner")
}

// clearEngine unsets the app's engine (the next first run auto-installs one).
func (a API) clearEngine() {
	a.svc.mu.RLock()
	pm := a.svc.pm
	a.svc.mu.RUnlock()
	if pm != nil {
		_ = pm.SetBinaryPath("")
	}
	a.svc.engMu.Lock()
	for k := range a.svc.engMsg {
		a.svc.engMsg[k] = ""
	}
	a.svc.engMu.Unlock()
}

// downloadVerified fetches url into dest and checks it against the sha256
// published at url+".sha256" (logged, not fatal, when none is published).
// progress is called with each new whole-percent download progress.
// cancel is called each read iteration; if it returns true the download is aborted.
func downloadVerified(url, dest string, logf func(string), progress func(int), cancel func() bool) error {
	var want string
	if resp, err := http.Get(url + ".sha256"); err == nil {
		if resp.StatusCode == http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if f := strings.Fields(string(body)); len(f) > 0 {
				want = f[0]
			}
		} else {
			resp.Body.Close()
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
					progress(pct)
				}
			}
		}
		if cancel != nil && cancel() {
			f.Close()
			os.Remove(dest)
			return fmt.Errorf("cancelled")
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
