package splash

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"splashmanager/logbuf"
	"time"

	"splashmanager/store"
)

// TestEngineInstallE2E downloads and installs the real latest release,
// resolves the installed engine and smokes it. Runs only with SPLASH_E2E=1
// (it pulls the ~100 MB archive).
func TestEngineInstallE2E(t *testing.T) {
	if os.Getenv("SPLASH_E2E") == "" {
		t.Skip("set SPLASH_E2E=1 to run the real release install")
	}
	withEnginesRoot(t)
	api := newEngineTestService(t)
	if err := api.InstallEngineWeb(""); err != nil {
		t.Fatal(err)
	}
	if s := waitInstallStatusIn(t, api, "installed", 10*time.Minute); !strings.HasPrefix(s, "installed ") {
		t.Fatalf("status: %q", s)
	}
	bin := filepath.Join(enginesRoot(), "current", "engine", "splash")
	resBin, resArgs, err := launchCmd(bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("resolved: %s %v", resBin, resArgs)
	full := append(append([]string{}, resArgs...), "serve", "--help")
	out, err := exec.Command(resBin, full...).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "usage: splash serve") {
		t.Fatalf("resolved engine failed serve --help: %v\n%s", err, out)
	}
}

// makeArchive writes a fake release archive: a top folder wrapping the
// engine, its metallib and a release.json, gzipped as the release names it.
func makeArchive(t *testing.T, version string) string {
	t.Helper()
	top := "splash-" + version + "-arm64-macos26"
	p := filepath.Join(t.TempDir(), top+".tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	entry := func(name, body string, mode int64) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	entry(top+"/", "", 0o755)
	entry(top+"/release.json", fmt.Sprintf(`{"version": %q}`+"\n", version), 0o644)
	entry(top+"/engine/splash", "\xcf\xfa\xed\xfe"+strings.Repeat("x", 16), 0o755)
	entry(top+"/install/launcher.py", "#\n", 0o644)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

// makeMLXServeArchive writes a fake mlx-serve release archive: a top folder
// wrapping the native binary and its lib dir, gzipped as the release names it.
func makeMLXServeArchive(t *testing.T, version string) string {
	return makeMLXServeArchiveWithBin(t, version, "\xcf\xfa\xed\xfe"+strings.Repeat("x", 16))
}

// makeMLXServeArchiveWithBin writes a fake mlx-serve release archive whose
// binary carries the given content — a shell script for exec-friendly tests.
func makeMLXServeArchiveWithBin(t *testing.T, version, binContent string) string {
	t.Helper()
	top := "mlx-serve-bin-macos-arm64"
	p := filepath.Join(t.TempDir(), top+".tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	entry := func(name, body string, mode int64) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	entry(top+"/", "", 0o755)
	entry(top+"/release.json", fmt.Sprintf(`{"version": %q}`+"\n", version), 0o644)
	entry(top+"/mlx-serve", binContent, 0o755)
	entry(top+"/lib/", "", 0o755)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func newEngineTestService(t *testing.T) API {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	// the download manager must not touch the real user queue in tests
	downloadsStatePath = filepath.Join(t.TempDir(), "downloads.json")
	svc := NewService("http://127.0.0.1:8000")
	svc.SetLogs(logbuf.New())
	svc.SetStore(st)
	return svc.API()
}

func withEnginesRoot(t *testing.T) {
	t.Helper()
	old := enginesRoot
	root := t.TempDir()
	enginesRoot = func() string { return root }
	t.Cleanup(func() { enginesRoot = old })
}

func TestEngineInstallSwitchRemove(t *testing.T) {
	withEnginesRoot(t)
	api := newEngineTestService(t)

	v, err := api.InstallEngineFromArchive(makeArchive(t, "9.9.9-m1"))
	if err != nil || v != "9.9.9-m1" {
		t.Fatalf("install: %q %v", v, err)
	}
	root := enginesRoot()
	if _, err := os.Stat(filepath.Join(root, "9.9.9-m1", "engine", "splash")); err != nil {
		t.Fatalf("engine not extracted: %v", err)
	}
	if got := currentEngineVersion(); got != "9.9.9-m1" {
		t.Fatalf("current: %q", got)
	}
	api.svc.mu.RLock()
	st := api.svc.st
	api.svc.mu.RUnlock()
	saved, _ := st.GetSetting("splash_path")
	if !strings.HasSuffix(saved, filepath.Join("current", "engine", "splash")) {
		t.Fatalf("splash_path not repointed: %q", saved)
	}

	// a second install becomes current, the list shows both newest first
	if v, err := api.InstallEngineFromArchive(makeArchive(t, "8.8.8")); err != nil || v != "8.8.8" {
		t.Fatalf("second install: %q %v", v, err)
	}
	engines := api.InstalledEngines()
	if len(engines) != 2 || engines[0].Version != "9.9.9-m1" || !engines[1].Current {
		t.Fatalf("list: %+v", engines)
	}
	if engines[1].Size <= 0 {
		t.Fatalf("size not counted: %+v", engines[1])
	}
	// both installs recorded their install time (store-backed)
	for _, e := range engines {
		if e.InstalledAt < time.Now().Unix()-60 || e.InstalledAt > time.Now().Unix() {
			t.Fatalf("installed_at not recorded: %+v", e)
		}
	}
	// a legacy dir with no record falls back to its dir mtime
	legacy := filepath.Join(root, "0.0.1-legacy")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyTime := time.Date(2024, 3, 5, 12, 0, 0, 0, time.UTC)
	if err := os.Chtimes(legacy, legacyTime, legacyTime); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range api.InstalledEngines() {
		if e.Version == "0.0.1-legacy" {
			found = true
			if e.InstalledAt != legacyTime.Unix() {
				t.Fatalf("legacy installed_at: got %d, want dir mtime %d", e.InstalledAt, legacyTime.Unix())
			}
		}
	}
	if !found {
		t.Fatal("legacy dir missing from listing")
	}
	if err := os.RemoveAll(legacy); err != nil {
		t.Fatal(err)
	}

	// removing the current one switches the app to the newest remaining
	if got, err := api.RemoveEngine("8.8.8"); err != nil || got != "9.9.9-m1" {
		t.Fatalf("remove current: switched to %q, %v", got, err)
	}
	if got := currentEngineVersion(); got != "9.9.9-m1" {
		t.Fatalf("not switched: %q", got)
	}
	// removing the last one unsets the engine (no engine configured)
	if got, err := api.RemoveEngine("9.9.9-m1"); err != nil || got != "" {
		t.Fatalf("remove last: %q %v", got, err)
	}
	if got := currentEngineVersion(); got != "" {
		t.Fatalf("current not cleared: %q", got)
	}
	if saved, _ := st.GetSetting("splash_path"); saved != "" {
		t.Fatalf("splash_path not cleared: %q", saved)
	}
	// the removed versions' install records were cleared with them
	for _, v := range []string{"9.9.9-m1", "8.8.8"} {
		if rec, _ := st.GetSetting(engineInstalledAtKey(EngineSplash, v)); rec != "" {
			t.Fatalf("installed_at record not cleared for %s: %q", v, rec)
		}
	}
}

func TestCustomLlamaRunnerLifecycle(t *testing.T) {
	withEnginesRoot(t)
	api := newEngineTestService(t)

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "llama-server")
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"llama.cpp version custom-build\"; fi\n"
	if err := os.WriteFile(src, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	runner, err := api.AddCustomLlamaRunner("prism-b12232", src)
	if err != nil {
		t.Fatal(err)
	}
	if runner.Tag != "prism-b12232" || runner.Version == "" {
		t.Fatalf("unexpected runner: %+v", runner)
	}
	if got := api.CustomLlamaRunners(); len(got) != 1 || got[0].Tag != runner.Tag {
		t.Fatalf("runner list: %+v", got)
	}
	if got := api.InstalledEnginesFor(EngineLlamaCpp); len(got) != 0 {
		t.Fatalf("custom runner leaked into official versions: %+v", got)
	}
	if _, err := api.AddCustomLlamaRunner("PRISM-B12232", src); err == nil {
		t.Fatal("duplicate tag accepted")
	}
	if err := api.SetCustomLlamaRunner(runner.ID); err != nil {
		t.Fatal(err)
	}
	if got := api.CustomLlamaRunners(); len(got) != 1 || !got[0].Current {
		t.Fatalf("runner not current: %+v", got)
	}
	api.svc.mu.RLock()
	st := api.svc.st
	api.svc.mu.RUnlock()
	if err := st.SetOverride(store.Override{
		ModelID: "model.gguf",
		Flags:   map[string]any{store.OverrideLlamaRunner: runner.ID},
	}); err != nil {
		t.Fatal(err)
	}
	if err := api.RemoveCustomLlamaRunner(runner.ID); err != nil {
		t.Fatal(err)
	}
	if got := api.CustomLlamaRunners(); len(got) != 0 {
		t.Fatalf("runner not removed: %+v", got)
	}
	ovr, err := st.Overrides("model.gguf")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := ovr.Flags[store.OverrideLlamaRunner]; exists {
		t.Fatalf("per-model runner override not cleared: %+v", ovr.Flags)
	}
}

func TestCustomLlamaRunnerZip(t *testing.T) {
	withEnginesRoot(t)
	api := newEngineTestService(t)

	src := filepath.Join(t.TempDir(), "llama.zip")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("bundle/bin/llama-server")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"version 1.2.3\"; fi\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	runner, err := api.AddCustomLlamaRunner("zip-runner", src)
	if err != nil {
		t.Fatal(err)
	}
	if runner.Version != "1.2.3" {
		t.Fatalf("version: %q", runner.Version)
	}
	if fi, err := os.Stat(runner.InstalledPath); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatalf("llama-server not executable: %v", err)
	}
}

func TestMLXServeEngineLifecycle(t *testing.T) {
	withEnginesRoot(t)
	api := newEngineTestService(t)

	// nothing managed for mlx-serve yet
	if got := api.InstalledEnginesFor(EngineMLXServe); len(got) != 0 {
		t.Fatalf("mlx-serve list not empty: %+v", got)
	}
	// installing an mlx-serve archive lands in its own namespace and makes it
	// current there
	if v, err := api.InstallEngineFromArchiveFor(EngineMLXServe, makeMLXServeArchive(t, "3.3.3")); err != nil || v != "3.3.3" {
		t.Fatalf("install mlx-serve: %q %v", v, err)
	}
	if got := currentMLXServeVersion(); got != "3.3.3" {
		t.Fatalf("mlx-serve current: %q", got)
	}
	engines := api.InstalledEnginesFor(EngineMLXServe)
	if len(engines) != 1 || !engines[0].Current || engines[0].Kind != EngineMLXServe {
		t.Fatalf("mlx-serve list: %+v", engines)
	}
	if got := api.InstalledEngines(); len(got) != 0 {
		t.Fatalf("splash list polluted by mlx-serve install: %+v", got)
	}
}

func TestReleaseCheckErrorDiagnostics(t *testing.T) {
	withEnginesRoot(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limit", http.StatusForbidden)
	}))
	defer srv.Close()
	old := paperniukLatestURL
	paperniukLatestURL = srv.URL
	defer func() { paperniukLatestURL = old }()

	api := newEngineTestService(t)
	if _, err := api.LatestEngineVersionFor(EngineSplash); err == nil {
		t.Fatal("expected release check error")
	}
	if got := api.EngineReleaseErrorFor(EngineSplash); !strings.Contains(got, "HTTP 403") {
		t.Fatalf("release error not persisted: %q", got)
	}
	recent := api.RecentLogs(20)
	found := false
	for _, line := range recent {
		if line.Source == "app" && strings.Contains(line.Text, "release check failed") && strings.Contains(line.Text, "HTTP 403") {
			found = true
		}
	}
	if !found {
		t.Fatalf("release failure missing from Logs: %+v", recent)
	}
}

func TestClearLogs(t *testing.T) {
	api := newEngineTestService(t)
	api.svc.logs.Push("app", "before clear")
	if got := len(api.RecentLogs(0)); got != 1 {
		t.Fatalf("before clear: %d lines, want 1", got)
	}
	if err := api.ClearLogs(); err != nil {
		t.Fatal(err)
	}
	if got := api.RecentLogs(0); len(got) != 0 {
		t.Fatalf("after ClearLogs: %v, want empty", got)
	}
}

func TestLatestEngineVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"tag_name":"1.2.3-m1"}`))
	}))
	defer srv.Close()
	old := paperniukLatestURL
	paperniukLatestURL = srv.URL
	defer func() { paperniukLatestURL = old }()

	v, err := newEngineTestService(t).LatestEngineVersion()
	if err != nil || v != "1.2.3-m1" {
		t.Fatalf("latest: %q %v", v, err)
	}
}

func waitInstallStatus(t *testing.T, api API, prefix string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	return waitInstallStatusIn(t, api, prefix, time.Until(deadline))
}

func waitInstallStatusIn(t *testing.T, api API, prefix string, d time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if s := api.EngineInstallStatus(); strings.HasPrefix(s, prefix) {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("install never reached %q: %q", prefix, api.EngineInstallStatus())
	return ""
}

func TestInstallEngineWeb(t *testing.T) {
	withEnginesRoot(t)
	api := newEngineTestService(t)

	archive := makeArchive(t, "1.2.3-m1")
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	name := filepath.Base(archive)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			w.Write([]byte(`{"tag_name":"1.2.3-m1"}`))
		case "/releases/download/1.2.3-m1/" + name:
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.Write(data)
		case "/releases/download/1.2.3-m1/" + name + ".sha256":
			w.Write([]byte(hex.EncodeToString(sum[:]) + "  " + name + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldArchive, oldLatest := paperniukArchiveURLFor, paperniukLatestURL
	paperniukArchiveURLFor = func(v string) string { return srv.URL + "/releases/download/" + v + "/" + name }
	paperniukLatestURL = srv.URL + "/releases/latest"
	defer func() { paperniukArchiveURLFor, paperniukLatestURL = oldArchive, oldLatest }()

	if err := api.InstallEngineWeb(""); err != nil { // "" = latest
		t.Fatal(err)
	}
	if s := waitInstallStatus(t, api, "installed"); !strings.HasSuffix(s, "1.2.3-m1") {
		t.Fatalf("status: %q", s)
	}
	if got := currentEngineVersion(); got != "1.2.3-m1" {
		t.Fatalf("current: %q", got)
	}

	// a wrong checksum must fail the install
	badSum := sum
	badSum[0] ^= 0xff
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/download/1.2.3-m1/" + name:
			w.Write(data)
		case "/releases/download/1.2.3-m1/" + name + ".sha256":
			w.Write([]byte(hex.EncodeToString(badSum[:]) + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv2.Close()
	paperniukArchiveURLFor = func(v string) string { return srv2.URL + "/releases/download/" + v + "/" + name }
	paperniukLatestURL = srv.URL + "/releases/latest"

	if err := api.InstallEngineWeb("1.2.3-m1"); err != nil {
		t.Fatal(err)
	}
	if s := waitInstallStatus(t, api, "failed:"); !strings.Contains(s, "checksum mismatch") {
		t.Fatalf("expected a checksum failure, got %q", s)
	}
}

func TestChipGenerationParsing(t *testing.T) {
	old := chipBrandString
	defer func() { chipBrandString = old }()
	for brand, want := range map[string]int{
		"Apple M1 Max":        1,
		"Apple M2":            2,
		"Apple M3 Pro":        3,
		"Apple M4":            4,
		"Apple M5 Pro":        5,
		"Intel Core i7-13700": 0,
		"":                    0,
		"GenuineIntel":        0,
	} {
		b := brand
		chipBrandString = func() string { return b }
		if got := chipGeneration(); got != want {
			t.Errorf("brand %q: generation = %d, want %d", brand, got, want)
		}
	}
}

func TestAneCalibrationStatusAndQueue(t *testing.T) {
	dir := t.TempDir()
	aneDir := filepath.Join(dir, "splash-ane")
	if err := os.MkdirAll(aneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := darwinCacheDirFunc
	darwinCacheDirFunc = func() string { return dir }
	defer func() { darwinCacheDirFunc = old }()

	api := newEngineTestService(t)
	info, err := api.AneCalibrationInfo()
	if err != nil || info.Calibrated || info.Records != 0 || info.Pending {
		t.Fatalf("empty calibration: %+v %v", info, err)
	}
	for _, tc := range []struct {
		name string
		when time.Time
	}{
		{"remembered-aaaaaaaaaaaaaaaa", time.Date(2025, 1, 2, 3, 4, 0, 0, time.Local)},
		{"remembered-bbbbbbbbbbbbbbbb", time.Date(2026, 1, 2, 3, 4, 0, 0, time.Local)},
	} {
		p := filepath.Join(aneDir, tc.name)
		if err := os.WriteFile(p, []byte("3:8:32.9"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, tc.when, tc.when); err != nil {
			t.Fatal(err)
		}
	}
	info, err = api.AneCalibrationInfo()
	if err != nil || !info.Calibrated || info.Records != 2 || !strings.HasPrefix(info.LastAt, "2026-01-02") {
		t.Fatalf("calibration status: %+v %v", info, err)
	}

	st := api.svc.st
	opts, _ := st.GetLaunchOptions()
	if opts == nil {
		opts = map[string]string{}
	}
	opts["ane"] = "off"
	if err := st.SetLaunchOptions(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CalibrateAne(); err == nil {
		t.Fatal("expected a refusal while the Neural Engine is disabled")
	}
	delete(opts, "ane")
	if err := st.SetLaunchOptions(opts); err != nil {
		t.Fatal(err)
	}
	info, err = api.CalibrateAne()
	if err != nil || !info.Pending {
		t.Fatalf("queued calibration: %+v %v", info, err)
	}
	if got, _ := st.GetLaunchOptions(); got[aneCalibrateOnceKey] != "1" {
		t.Fatalf("one-shot not persisted: %v", got)
	}

	joined := strings.Join(buildServeArgs("m", "/models/m", nil, map[string]string{aneCalibrateOnceKey: "1"}, 8000, false), " ")
	if !strings.Contains(joined, "--recalibrate-ane") || strings.Contains(joined, "ane_calibrate_once") {
		t.Fatalf("serve args must carry the flag only: %s", joined)
	}
}

// The Splash release source follows the chip: M3+ talks to incoai
// (latest tag + archive download), M1/M2 and unknown chips to the
// paperniuk port. Both URL vars are stubbed to servers that record
// which one was hit.
func TestSplashSourceFollowsChip(t *testing.T) {
	withEnginesRoot(t)
	var pulpHits, incoHits int
	pulpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		pulpHits++
		w.Write([]byte(`{"tag_name":"1.2.3-m1"}`))
	}))
	defer pulpSrv.Close()
	incoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		incoHits++
		w.Write([]byte(`{"tag_name":"1.2.3"}`))
	}))
	defer incoSrv.Close()

	oldPulp, oldPulpArc := paperniukLatestURL, paperniukArchiveURLFor
	oldInco, oldIncoArc := incoaiLatestURL, incoaiArchiveURLFor
	oldBrand := chipBrandString
	defer func() {
		paperniukLatestURL, paperniukArchiveURLFor = oldPulp, oldPulpArc
		incoaiLatestURL, incoaiArchiveURLFor = oldInco, oldIncoArc
		chipBrandString = oldBrand
	}()
	paperniukLatestURL = pulpSrv.URL
	incoaiLatestURL = incoSrv.URL
	paperniukArchiveURLFor = func(v string) string { return pulpSrv.URL + "/paperniuk/" + v }
	incoaiArchiveURLFor = func(v string) string { return incoSrv.URL + "/incoai/" + v }

	api := newEngineTestService(t)
	chipBrandString = func() string { return "Apple M1 Max" }
	if v, err := api.LatestEngineVersionFor(EngineSplash); err != nil || v != "1.2.3-m1" {
		t.Fatalf("M1 latest: %q %v", v, err)
	}
	if got := splashArchiveURLForRepo(api.splashRepo(), "1.2.3-m1"); !strings.Contains(got, "/paperniuk/") {
		t.Fatalf("M1 archive URL: %q", got)
	}

	chipBrandString = func() string { return "Apple M3 Max" }
	if v, err := api.LatestEngineVersionFor(EngineSplash); err != nil || v != "1.2.3" {
		t.Fatalf("M3 latest: %q %v", v, err)
	}
	if got := splashArchiveURLForRepo(api.splashRepo(), "1.2.3"); !strings.Contains(got, "/incoai/") {
		t.Fatalf("M3 archive URL: %q", got)
	}
	if pulpHits == 0 || incoHits == 0 {
		t.Fatalf("expected both sources hit, paperniuk=%d incoai=%d", pulpHits, incoHits)
	}

	// A manual override beats the chip: on M3, paperniuk still wins
	// when the user picks it (and the reverse on M1).
	if _, err := api.SetSplashEngineSource("paperniuk"); err != nil {
		t.Fatal(err)
	}
	if v, err := api.LatestEngineVersionFor(EngineSplash); err != nil || v != "1.2.3-m1" {
		t.Fatalf("override latest: %q %v", v, err)
	}
	info, err := api.SplashChipInfo()
	if err != nil || info.Source != "paperniuk/splash" || info.AutoSource != "incoai/splash" ||
		info.Override != "paperniuk" || info.Generation != 3 || info.Brand != "Apple M3 Max" {
		t.Fatalf("chip info under override: %+v %v", info, err)
	}
	if _, err := api.SetSplashEngineSource("auto"); err != nil {
		t.Fatal(err)
	}
	if info, _ := api.SplashChipInfo(); info.Source != "incoai/splash" || info.Override != "" {
		t.Fatalf("auto not restored: %+v", info)
	}
	if _, err := api.SetSplashEngineSource("bogus"); err == nil {
		t.Fatal("expected an error for a bogus source")
	}
}
