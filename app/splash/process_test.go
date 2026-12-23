package splash

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"splashmanager/store"
)

func TestBuildServeArgsSplashANEOptions(t *testing.T) {
	args := buildServeArgs("m", "/models/m", map[string]any{
		store.OverrideKVFormat: "bf16",
		"ane":                  "off",
		"recalibrate_ane":      "on",
		"ane_ffn_share":        "0.25",
		"ane_ffn_minimum_rows": "512",
	}, nil, 8000, false)
	joined := strings.Join(args, " ")
	for _, want := range []string{"--disable-ane", "--recalibrate-ane", "--ane-ffn-share 0.25", "--ane-ffn-minimum-rows 512"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
}

func TestBuildServeArgsKVFormatDefaultInt8(t *testing.T) {
	args := buildServeArgs("m", "/models/m", map[string]any{}, nil, 8000, false)
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--kv-format") {
		t.Fatalf("default KV format must omit --kv-format (int8 engine default): %s", joined)
	}

	args = buildServeArgs("m", "/models/m", map[string]any{store.OverrideKVFormat: "int8"}, nil, 8000, false)
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "--kv-format int8") {
		t.Fatalf("explicit legacy int8 must still map to int8: %s", joined)
	}

	args = buildServeArgs("m", "/models/m", map[string]any{store.OverrideKVFormat: "bf16"}, nil, 8000, false)
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "--kv-format bf16") {
		t.Fatalf("bf16 must map to bf16: %s", joined)
	}
}

// The new per-model Splash precision knobs: omitted at the engine default,
// spelled when set. Unknown asymmetric-KV keys (TurboQuant-style
// kv_k_bits/kv_v_bits, which splash serve does not define) must never reach
// argv — buildServeArgs only emits keys in serveFlags.
func TestBuildServeArgsSplashPrecisionOptions(t *testing.T) {
	args := buildServeArgs("m", "/models/m", map[string]any{}, nil, 8000, false)
	joined := strings.Join(args, " ")
	for _, banned := range []string{"--cached-states", "--activations", "--max-concurrent-requests", "--sparse-kv-memory", "--verify-rows"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("default must omit %q in %q", banned, joined)
		}
	}

	args = buildServeArgs("m", "/models/m", map[string]any{
		store.OverrideCachedStates:  "exact",
		store.OverrideActivations:   "bf16",
		store.OverrideMaxConcurrent: "8",
		store.OverrideSparseKVMem:   "1200M",
		store.OverrideVerifyRows:    "all",
		"kv_k_bits":                 "8",
		"kv_v_bits":                 "3",
	}, nil, 8000, false)
	joined = strings.Join(args, " ")
	for _, want := range []string{
		"--cached-states exact",
		"--activations bf16",
		"--max-concurrent-requests 8",
		"--sparse-kv-memory 1200M",
		"--verify-rows all",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	for _, banned := range []string{"--kv-k-bits", "--kv-v-bits", "kv_k_bits", "kv_v_bits"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("unknown asymmetric-KV key leaked into argv: %q in %q", banned, joined)
		}
	}
}

func TestBuildServeArgs(t *testing.T) {
	draft := filepath.Join(t.TempDir(), "gemma-dflash2")
	if err := os.MkdirAll(draft, 0o755); err != nil {
		t.Fatal(err)
	}
	args := buildServeArgs("gemma-test", "/models/x", map[string]any{
		store.OverrideMaxContext: "32768",
		store.OverrideExpertMem:  "4294967296",
		store.OverrideDraftPath:  draft,
	}, map[string]string{
		"max_memory":       "auto",
		"max_cache_disk":   "17179869184",
		"idle_sleep":       "allow",
		"persistent_cache": "on",
		"prefill_bound_ms": "2000",
		"activations":      "bf16", // serve accepts it on 1.7.3
		"relaunch_context": "1024", // serve-native-only — must be dropped
		"unknown_option":   "x",
	}, 8000, false)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"serve --model local/gemma-test --model-dir /models/x --port 8000 --offline",
		"--allow-idle-sleep",
		"--draft-model " + draft,
		"--max-context 32768",
		"--max-memory auto",
		"--max-cache-disk 17179869184",
		"--activations bf16",
		"--prefill-bound-ms 2000",
		"--persistent-cache",
		"--cache-dir " + filepath.Join(store.DataDir(), "cache", "gemma-test"),
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %s", want, joined)
		}
	}
	for _, banned := range []string{"--relaunch-context", "--unknown-option", "--max-image-patches", "--persistent-cache on"} {
		if strings.Contains(joined, banned) {
			t.Errorf("unexpected %q in %s", banned, joined)
		}
	}
}

func TestBuildServeArgsSplashMmproj(t *testing.T) {
	mmproj := filepath.Join(t.TempDir(), "mmproj-BF16.gguf")
	if err := os.WriteFile(mmproj, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// present on disk: --mmproj rides (Splash GGUF vision)
	joined := strings.Join(buildServeArgs("m", "/models/gg", map[string]any{
		store.OverrideSplashMmproj: mmproj,
	}, nil, 8000, false), " ")
	if !strings.Contains(joined, "--mmproj "+mmproj) {
		t.Fatalf("missing --mmproj in %q", joined)
	}
	// stale path: skipped, like draft_path (never a dangling flag)
	joined = strings.Join(buildServeArgs("m", "/models/gg", map[string]any{
		store.OverrideSplashMmproj: filepath.Join(t.TempDir(), "gone.gguf"),
	}, nil, 8000, false), " ")
	if strings.Contains(joined, "--mmproj") {
		t.Fatalf("stale mmproj must be omitted: %q", joined)
	}
	// unset: omitted (the GGUF serves text-only on Splash)
	joined = strings.Join(buildServeArgs("m", "/models/gg", nil, nil, 8000, false), " ")
	if strings.Contains(joined, "--mmproj") {
		t.Fatalf("unset mmproj must be omitted: %q", joined)
	}
}

func TestBuildServeArgsDefaults(t *testing.T) {
	// the app default keeps the SSD cache persistent under the app data dir
	// (the engine has no flag to relocate its temporary cache)
	args := buildServeArgs("m", "/models/y", nil, nil, 8123, false)
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"serve --model local/m --model-dir /models/y --port 8123 --offline",
		"--persistent-cache",
		"--cache-dir " + filepath.Join(store.DataDir(), "cache", "m"),
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, args)
		}
	}
	// older engines take the spelled value
	if v := strings.Join(buildServeArgs("m", "/models/y", nil, nil, 8123, true), " "); !strings.Contains(v, "--persistent-cache on") {
		t.Errorf("value-form flag missing: %q", v)
	}
}

func TestBuildServeArgsCacheDisabledByQuotaZero(t *testing.T) {
	// the engine refuses --persistent-cache with the SSD cache turned off
	joined := strings.Join(buildServeArgs("m", "/models/y", nil, map[string]string{"max_cache_disk": "0"}, 8000, false), " ")
	if strings.Contains(joined, "--persistent-cache") || strings.Contains(joined, "--cache-dir") {
		t.Errorf("persistent cache passed with max_cache_disk 0: %q", joined)
	}
}

func TestBuildServeArgsCacheOff(t *testing.T) {
	args := buildServeArgs("m", "/models/y", nil, map[string]string{"persistent_cache": "off"}, 8000, false)
	if strings.Contains(strings.Join(args, " "), "--cache-dir") {
		t.Errorf("cache dir passed with persistent cache off: %q", args)
	}
}

func TestBuildServeArgsCachePerModel(t *testing.T) {
	// a custom cache root still gets one subfolder per model
	args := buildServeArgs("unsloth/Qwen4-35B", "/models/y", nil,
		map[string]string{"cache_dir": "/tmp/cache-root"}, 8000, false)
	want := "--cache-dir /tmp/cache-root/unsloth__Qwen4-35B"
	if joined := strings.Join(args, " "); !strings.Contains(joined, want) {
		t.Errorf("missing %q in %s", want, joined)
	}
}

func TestModelCacheDirName(t *testing.T) {
	for in, want := range map[string]string{
		"unsloth/Qwen4-35B-A3B-MLX-4bit": "unsloth__Qwen4-35B-A3B-MLX-4bit",
		"plain-name":                     "plain-name",
		"we:ird name!":                   "we_ird_name_",
		"":                               "model",
	} {
		if got := modelCacheDirName(in); got != want {
			t.Errorf("modelCacheDirName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPersistentCacheTakesValue(t *testing.T) {
	// a store_true engine rejects the spelled value with argparse's complaint
	bare := filepath.Join(t.TempDir(), "bare.sh")
	os.WriteFile(bare, []byte("#!/bin/sh\necho 'splash: error: unrecognized arguments: on' >&2\nexit 2\n"), 0755)
	if persistentCacheTakesValue(bare, nil) {
		t.Error("bare-flag engine detected as value-flag")
	}
	// a value-flag engine accepts "on" and fails later validation instead
	val := filepath.Join(t.TempDir(), "val.sh")
	os.WriteFile(val, []byte("#!/bin/sh\necho 'error: model dir /nonexistent not found' >&2\nexit 2\n"), 0755)
	if !persistentCacheTakesValue(val, nil) {
		t.Error("value-flag engine detected as bare-flag")
	}
}

func TestLaunchCmd(t *testing.T) {
	machO := append([]byte{0xcf, 0xfa, 0xed, 0xfe}, make([]byte, 16)...)
	resolve := func(p string) string {
		r, err := filepath.EvalSymlinks(p) // macOS: t.TempDir() lives under /var
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	write := func(path string, data []byte) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// a checkout: engine + shell wrapper at the root
	co := resolve(t.TempDir())
	write(filepath.Join(co, "splash"), []byte("#!/bin/sh\n"))
	write(filepath.Join(co, "install", "launcher.py"), []byte("#"))
	write(filepath.Join(co, "engine", "splash"), machO)
	// a packaged runtime (e.g. Splash.app's): no wrapper, vendored python
	pk := resolve(t.TempDir())
	write(filepath.Join(pk, "install", "launcher.py"), []byte("#"))
	write(filepath.Join(pk, "python", "bin", "python3"), []byte("#!/bin/sh\nexit 0\n"))
	write(filepath.Join(pk, "engine", "splash"), machO)

	// engine of a checkout → the wrapper
	got, args, err := launchCmd(filepath.Join(co, "engine", "splash"))
	if err != nil || got != filepath.Join(co, "splash") || args != nil {
		t.Fatalf("checkout engine: %q %v %v", got, args, err)
	}
	// the wrapper itself → itself
	if got, args, err = launchCmd(filepath.Join(co, "splash")); err != nil || got != filepath.Join(co, "splash") || args != nil {
		t.Fatalf("wrapper: %q %v %v", got, args, err)
	}
	// engine of a packaged runtime → its python + launcher.py
	wantArgs := []string{"-u", filepath.Join(pk, "install", "launcher.py")}
	if got, args, err = launchCmd(filepath.Join(pk, "engine", "splash")); err != nil || got != filepath.Join(pk, "python", "bin", "python3") || !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("packaged engine: %q %v %v", got, args, err)
	}
	// the runtime root directory and launcher.py itself resolve the same
	if got, args, err = launchCmd(pk); err != nil || got != filepath.Join(pk, "python", "bin", "python3") || !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("packaged root dir: %q %v %v", got, args, err)
	}
	if got, args, err = launchCmd(filepath.Join(pk, "install", "launcher.py")); err != nil || got != filepath.Join(pk, "python", "bin", "python3") || !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("launcher.py: %q %v %v", got, args, err)
	}
	// a .app bundle directory → its embedded runtime
	bundle := filepath.Join(resolve(t.TempDir()), "Splash.app")
	res := filepath.Join(bundle, "Contents", "Resources", "splash")
	write(filepath.Join(res, "install", "launcher.py"), []byte("#"))
	write(filepath.Join(res, "python", "bin", "python3"), []byte("#!/bin/sh\nexit 0\n"))
	write(filepath.Join(res, "engine", "splash"), machO)
	if got, args, err = launchCmd(bundle); err != nil || got != filepath.Join(res, "python", "bin", "python3") || args[1] != filepath.Join(res, "install", "launcher.py") {
		t.Fatalf("app bundle: %q %v %v", got, args, err)
	}
	// a lone engine with no runtime around → a clear error
	lone := filepath.Join(resolve(t.TempDir()), "splash")
	write(lone, machO)
	if _, _, err = launchCmd(lone); err == nil || !strings.Contains(err.Error(), "launcher") {
		t.Fatalf("lone engine: %v", err)
	}
	// missing path → error
	if _, _, err = launchCmd(filepath.Join(co, "missing")); err == nil {
		t.Fatal("expected error for missing path")
	}
}

func TestEnginePort(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// free port: used as-is, nothing repointed
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, free, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	svc := NewService("http://127.0.0.1:" + free)
	svc.SetStore(st)
	if got, err := svc.pm.enginePort(); err != nil || got != mustAtoi(free) {
		t.Fatalf("free port changed: %d %v", got, err)
	}

	// occupied port: next free one wins, base repointed and persisted
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, busy, _ := net.SplitHostPort(ln.Addr().String())
	svc.SetBase("http://127.0.0.1:" + busy)
	got, err := svc.pm.enginePort()
	if err != nil {
		t.Fatal(err)
	}
	want := strconv.Itoa(got)
	if got <= mustAtoi(busy) || !portFree("127.0.0.1", got) {
		t.Fatalf("occupied port %s not avoided: %d", busy, got)
	}
	if base := svc.RelayBase(); !strings.HasSuffix(base, "127.0.0.1:"+want) {
		t.Fatalf("client not repointed: %s", base)
	}
	if saved, _ := st.GetSetting("splash_base"); !strings.HasSuffix(saved, "127.0.0.1:"+want) {
		t.Fatalf("splash_base not persisted: %q", saved)
	}
}

func mustAtoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		panic(err)
	}
	return n
}

// writeFakeRuntime lays out a minimal Splash runtime the launch resolution
// accepts (install/launcher.py + a `splash` wrapper) whose wrapper runs the
// given body.
func writeFakeRuntime(t *testing.T, wrapperBody string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "runtime")
	if err := os.MkdirAll(filepath.Join(root, "install"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "install", "launcher.py"), []byte("print('ok')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(root, "splash")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\n# splash fake wrapper\n"+wrapperBody), 0o755); err != nil {
		t.Fatal(err)
	}
	return wrapper
}

func TestLoadModelFallsBackToMLXServe(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	// a free port: the load probe must not hit a real engine listening on
	// a well-known port (the machine may be running one)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, free, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	s := NewService("http://127.0.0.1:" + free)
	s.SetStore(st)
	pm := s.pm

	// mlx-serve is installed as a working fake (a sleeping script) so the
	// fallback has somewhere to land
	if _, err := s.API().InstallEngineFromArchiveFor(EngineMLXServe, makeMLXServeArchiveWithBin(t, "9.9.9", "#!/bin/sh\nsleep 300\n")); err != nil {
		t.Fatal(err)
	}
	// splash_path points at a launcher that dies instantly — the chain is
	// splash (fails) → mlx-serve (the managed install)
	if err := pm.SetBinaryPath(writeFakeRuntime(t, "exit 1\n")); err != nil {
		t.Fatal(err)
	}
	if err := pm.LoadModel("m1"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pm.mu.Lock()
		kind, remaining := pm.curKind, len(pm.chain)
		pm.mu.Unlock()
		if kind == EngineMLXServe && remaining == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	pm.mu.Lock()
	kind, status, remaining := pm.curKind, pm.status, len(pm.chain)
	pm.mu.Unlock()
	if kind != EngineMLXServe {
		t.Fatalf("fallback did not reach mlx-serve: kind=%q status=%q remaining=%d", kind, status, remaining)
	}
	if status != "starting" {
		t.Fatalf("the fallback engine is not running: %q", status)
	}
	pm.stop()
}

func TestFallbackChainExhaustedFails(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm

	// only a failing splash: mlx-serve is not installed, so the chain is
	// splash (2 failed starts) → skip → exhausted
	if err := pm.SetBinaryPath(writeFakeRuntime(t, "exit 1\n")); err != nil {
		t.Fatal(err)
	}
	if err := pm.LoadModel("m1"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		pm.mu.Lock()
		remaining := len(pm.chain)
		status := pm.status
		pm.mu.Unlock()
		if remaining == 0 && status == "failed" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	pm.mu.Lock()
	remaining, status := len(pm.chain), pm.status
	pm.mu.Unlock()
	if remaining != 0 || status != "failed" {
		t.Fatalf("exhausted chain must end failed: remaining=%d status=%q", remaining, status)
	}
	if !strings.Contains(pm.triedSnapshot(), "mlx-serve not installed") {
		t.Fatalf("the exhausted summary must name the skipped engine: %q", pm.triedSnapshot())
	}
	pm.stop()
}

func TestPinnedEngineMissingUsesDefault(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	// the model pins mlx-serve, which is not installed: the load must use the
	// default engine (splash) instead of failing
	if err := st.SetOverride(store.Override{ModelID: "m1", Flags: map[string]any{store.OverrideEngine: "mlx-serve"}}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	if err := pm.SetBinaryPath(writeFakeRuntime(t, "exit 1\n")); err != nil {
		t.Fatal(err)
	}
	if err := pm.LoadModel("m1"); err != nil {
		t.Fatalf("a pinned engine that is not installed must fall back to the default, got %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pm.mu.Lock()
		kind := pm.curKind
		pm.mu.Unlock()
		if kind == EngineSplash {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	pm.mu.Lock()
	kind := pm.curKind
	pm.mu.Unlock()
	if kind != EngineSplash {
		t.Fatalf("default engine not used: kind=%q", kind)
	}
	pm.stop()
}

func TestLoadModelWithOverridesEngineForOneLoad(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetOverride(store.Override{ModelID: "m1", Flags: map[string]any{store.OverrideEngine: "splash"}}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	// mlx-serve installed: the per-load choice runs it although the model pins splash
	if _, err := s.API().InstallEngineFromArchiveFor(EngineMLXServe, makeMLXServeArchiveWithBin(t, "9.9.9", "#!/bin/sh\nsleep 300\n")); err != nil {
		t.Fatal(err)
	}
	if err := pm.SetBinaryPath(writeFakeRuntime(t, "sleep 300\n")); err != nil {
		t.Fatal(err)
	}
	if err := pm.LoadModelWith("m1", LoadChoice{Kind: EngineMLXServe}); err != nil {
		t.Fatal(err)
	}
	pm.mu.Lock()
	kind := pm.curKind
	pm.mu.Unlock()
	if kind != EngineMLXServe {
		t.Fatalf("per-load choice ignored: kind=%q", kind)
	}
	if ov, _ := st.Overrides("m1"); ov.Flags[store.OverrideEngine] != "splash" {
		t.Fatalf("per-load choice must not change the saved override: %v", ov.Flags)
	}
	pm.stop()
}

func TestResidentMLXSwitchKeepsResidentModel(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetLaunchOptions(map[string]string{"resident_models": "4"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"m1", "m2"} {
		if err := st.UpsertModel(store.Model{ID: id, Path: filepath.Join(t.TempDir(), id)}); err != nil {
			t.Fatal(err)
		}
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	pm.curKind = EngineMLXServe
	pm.status = "ready"
	pm.loadID = "m1"
	pm.residents = map[string]int64{"m1": 100, "m2": 200}
	if err := pm.LoadModel("m2"); err != nil {
		t.Fatalf("already resident model must switch in memory: %v", err)
	}
	if pm.Serving() != "m2" || pm.Status() != "ready" {
		t.Fatalf("resident switch state: serving=%q status=%q", pm.Serving(), pm.Status())
	}
}

func TestResidentLimitValidationAndDefaults(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	pm.curKind = EngineMLXServe
	if got := pm.ResidentLimit(); got != 1 {
		t.Fatalf("default resident limit = %d, want 1", got)
	}
	if err := s.API().SaveLaunchOptions(map[string]string{"resident_models": "11"}); err == nil {
		t.Fatal("resident_models=11 must fail validation")
	}
	if err := s.API().SaveLaunchOptions(map[string]string{"resident_models": "4"}); err != nil {
		t.Fatal(err)
	}
	if got := pm.ResidentLimit(); got != 4 {
		t.Fatalf("resident limit = %d, want 4", got)
	}
	pm.residents = map[string]int64{"m1": 100, "m2": 200}
	if victim, err := pm.EvictLRU("m2"); err != nil || victim != "" {
		t.Fatalf("under resident limit must not evict: victim=%q err=%v", victim, err)
	}
	if got := pm.ResidentModels(); len(got) != 2 || got[0] != "m1" || got[1] != "m2" {
		t.Fatalf("resident models = %v, want [m1 m2]", got)
	}
}

// At the cap, EvictLRU drops the least-recently-used resident that is not
// the requested model (models without a registry path evict locally, no
// engine call), and refuses when nothing is evictable.
func TestResidentEvictLRUAtCap(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetLaunchOptions(map[string]string{"resident_models": "2"}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	pm.curKind = EngineMLXServe
	pm.status = "ready"
	pm.residents = map[string]int64{"m1": 100, "m2": 200}

	// cap reached, loading m3: m1 is least recent and not requested
	victim, err := pm.EvictLRU("m3")
	if err != nil || victim != "m1" {
		t.Fatalf("victim = %q err = %v, want m1", victim, err)
	}
	if got := pm.ResidentModels(); len(got) != 1 || got[0] != "m2" {
		t.Fatalf("residents after evict = %v, want [m2]", got)
	}

	// requested model is the only resident at cap 1 (post-downgrade):
	// nothing evictable (never evict the requested model) -> error.
	if err := st.SetLaunchOptions(map[string]string{"resident_models": "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := pm.EvictLRU("m2"); err == nil {
		t.Fatal("evicting the only resident (the requested model) must fail")
	}
	// downgrade does not silently unload: m2 is still resident.
	if got := pm.ResidentModels(); len(got) != 1 || got[0] != "m2" {
		t.Fatalf("downgrade must not unload running models: %v", got)
	}
}

// Splash and llama.cpp stay single-model: the resident cap is forced to 1
// even when the setting says more, and LRU eviction is mlx-serve only.
func TestResidentCapForcedOneForOtherEngines(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetLaunchOptions(map[string]string{"resident_models": "4"}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	for _, kind := range []EngineKind{EngineSplash, EngineLlamaCpp} {
		pm.curKind = kind
		if got := pm.ResidentLimit(); got != 1 {
			t.Fatalf("%s: resident limit = %d, want forced 1", kind, got)
		}
		if _, err := pm.EvictLRU("m1"); err == nil {
			t.Fatalf("%s: EvictLRU must be mlx-serve only", kind)
		}
	}
}

func TestStopClearsFailureAndLoadProgress(t *testing.T) {
	p := &ProcessManager{status: "failed", loadID: "old-model"}
	p.mu.Lock()
	p.lastErr = "old engine failure"
	p.stage = "warming"
	p.warmN, p.warmM = 3, 6
	p.mu.Unlock()

	p.stop()

	p.mu.Lock()
	status, loadID, lastErr, stage := p.status, p.loadID, p.lastErr, p.stage
	p.mu.Unlock()
	if status != "stopped" || loadID != "old-model" {
		t.Fatalf("stop state = status %q loadID %q", status, loadID)
	}
	if lastErr != "" || stage != "starting" {
		t.Fatalf("stop kept stale failure state: error=%q stage=%q", lastErr, stage)
	}
}

func TestIsServingIgnoresFailedLoads(t *testing.T) {
	// a failed (or stopped) load keeps its loadID for the UI, but it is
	// not serving anymore — the delete guard must not refuse forever
	cases := []struct {
		name   string
		pm     *ProcessManager
		id     string
		served bool
	}{
		{name: "failed load", pm: &ProcessManager{status: "failed", loadID: "m"}, id: "m"},
		{name: "stopped load", pm: &ProcessManager{status: "stopped", loadID: "m"}, id: "m"},
		{name: "starting load", pm: &ProcessManager{status: "starting", loadID: "m"}, id: "m", served: true},
		{name: "ready load", pm: &ProcessManager{status: "ready", loadID: "m"}, id: "m", served: true},
		{name: "other model ready", pm: &ProcessManager{status: "ready", loadID: "other"}, id: "m"},
		{name: "mlx resident ready", pm: &ProcessManager{status: "ready", loadID: "other", curKind: EngineMLXServe, residents: map[string]int64{"m": 1}}, id: "m", served: true},
		{name: "mlx resident after failure", pm: &ProcessManager{status: "failed", loadID: "m", curKind: EngineMLXServe, residents: map[string]int64{"m": 1}}, id: "m"},
		{name: "splash resident map ignored", pm: &ProcessManager{status: "ready", loadID: "other", curKind: EngineSplash, residents: map[string]int64{"m": 1}}, id: "m"},
	}
	for _, tc := range cases {
		if got := tc.pm.IsServing(tc.id); got != tc.served {
			t.Fatalf("%s: IsServing = %v, want %v", tc.name, got, tc.served)
		}
	}
}

func TestForgetModelClearsStaleLoad(t *testing.T) {
	p := &ProcessManager{
		status:    "failed",
		loadID:    "gone",
		residents: map[string]int64{"gone": 1, "kept": 2},
	}
	p.ForgetModel("gone")
	if p.loadID != "" {
		t.Fatalf("loadID = %q, want cleared", p.loadID)
	}
	if _, ok := p.residents["gone"]; ok {
		t.Fatalf("residents still holds the forgotten model: %v", p.residents)
	}
	if _, ok := p.residents["kept"]; !ok {
		t.Fatalf("residents lost an unrelated model: %v", p.residents)
	}
}

func TestFailureMessageKeepsEngineTail(t *testing.T) {
	p := &ProcessManager{
		tried:   []string{"splash: failed to stay up"},
		lastErr: "serves text only: vision tensor shape mismatch: x\n$ python launcher.py serve --model m\nerror: cannot prepare /m: only fractional_q4 draft loads quantized weights\n",
	}
	p.mu.Lock()
	msg := p.failureMessageLocked("m")
	p.mu.Unlock()
	if !strings.Contains(msg, "all engines failed for m") || !strings.Contains(msg, "error: cannot prepare /m") {
		t.Fatalf("failure message lost the engine lines: %q", msg)
	}
	if strings.Contains(msg, "$ python") {
		t.Fatalf("command echo leaked into the failure message: %q", msg)
	}

	// no engine tail -> bare summary, no dangling separator
	p2 := &ProcessManager{tried: []string{"splash: failed to stay up"}}
	p2.mu.Lock()
	msg2 := p2.failureMessageLocked("m")
	p2.mu.Unlock()
	if want := "all engines failed for m — splash: failed to stay up"; msg2 != want {
		t.Fatalf("no-tail message = %q, want %q", msg2, want)
	}

	// the tail keeps only the last n lines
	got := lastLines("l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10", 8)
	lines := strings.Split(got, "\n")
	if len(lines) != 8 || lines[0] != "l3" || lines[7] != "l10" {
		t.Fatalf("lastLines cap = %q", got)
	}
}

func TestFallbackAfterFailureKeepsEngineTail(t *testing.T) {
	p := &ProcessManager{
		status:  "failed",
		loadID:  "m",
		curKind: EngineSplash,
		lastErr: "serves text only: vision tensor shape mismatch: x\nerror: cannot prepare /m: only fractional_q4 draft loads quantized weights",
	}
	p.fallbackAfterFailure()
	p.mu.Lock()
	msg, status := p.lastErr, p.status
	p.mu.Unlock()
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
	if !strings.Contains(msg, "all engines failed for m") || !strings.Contains(msg, "fractional_q4 draft loads quantized weights") {
		t.Fatalf("terminal failure lost the engine error lines: %q", msg)
	}
}

func TestLoadFailedPreservesErrorThroughStop(t *testing.T) {
	p := &ProcessManager{status: "starting", loadID: "m1"}
	p.chain = nil

	p.loadFailed("m1", "unsupported model_type")

	p.mu.Lock()
	status, lastErr := p.status, p.lastErr
	p.mu.Unlock()
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
	if !strings.Contains(lastErr, "unsupported model_type") {
		t.Fatalf("last error lost through stop handoff: %q", lastErr)
	}
}

// stop runs on every load/unload/quit — repeated stops (Load → stop → Load →
// stop → Unload → stop) must not panic closing an already-closed quit channel.
func TestStopIdempotent(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	if err := pm.SetBinaryPath(writeFakeRuntime(t, "exit 1\n")); err != nil {
		t.Fatal(err)
	}
	// a load starts the supervisor (quit_A); every later stop closes the
	// current quit exactly once
	_ = pm.LoadModel("m1")
	pm.stop()
	pm.stop()
	_ = pm.LoadModel("m1")
	pm.stop()
	pm.stop()
	if err := pm.UnloadModel(); err != nil {
		t.Fatal(err)
	}
}

// GGUF models default to llama.cpp (the priority engine for GGUF) when
// the per-model override is unset — and the auto chain keeps splash and
// mlx-serve as the fallbacks behind it.
func TestGGUFDefaultsToLlamaCpp(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "gg", Path: filepath.Join(t.TempDir(), "gg"), Format: "gguf"}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, free, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	s := NewService("http://127.0.0.1:" + free)
	s.SetStore(st)
	pm := s.pm

	// llama.cpp usable: the gguf default must pick it FIRST — no splash
	// or mlx-serve failure cycle in between. The model dir needs a .gguf
	// file (launchLlamaCpp resolves it), so write one.
	modelDir := filepath.Join(t.TempDir(), "gg")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modelDir, "m.gguf"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "gg", Path: modelDir, Format: "gguf"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(llamaCppEnginesRoot(), "b1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(llamaCppEnginesRoot(), "b1", "llama-server"), []byte("#!/bin/sh\nsleep 300\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b1", filepath.Join(llamaCppEnginesRoot(), "current")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.API().InstallEngineFromArchiveFor(EngineMLXServe, makeMLXServeArchiveWithBin(t, "1.0.0", "#!/bin/sh\nsleep 300\n")); err != nil {
		t.Fatal(err)
	}
	if err := pm.SetBinaryPath(writeFakeRuntime(t, "sleep 300\n")); err != nil {
		t.Fatal(err)
	}
	if err := pm.LoadModel("gg"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pm.mu.Lock()
		kind := pm.curKind
		pm.mu.Unlock()
		if kind == EngineLlamaCpp {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	pm.mu.Lock()
	kind, chain := pm.curKind, append([]EngineKind(nil), pm.chain...)
	pm.mu.Unlock()
	if kind != EngineLlamaCpp {
		t.Fatalf("gguf default must pick llama.cpp first, saw %q", kind)
	}
	if len(chain) != 2 || chain[0] != EngineSplash || chain[1] != EngineMLXServe {
		t.Fatalf("the auto chain must keep splash then mlx-serve as the gguf fallback: %v", chain)
	}
	pm.stop()
}

func TestTailBuf(t *testing.T) {
	tb := newTailBuf(24)
	_, _ = tb.Write([]byte("first line\nsecond line\n"))
	got := tb.String()
	if got != "first line\nsecond line\n" {
		t.Fatalf("short write kept: %q", got)
	}
	_, _ = tb.Write([]byte("0123456789abcdefx\n")) // overflows: trims to whole lines
	if got = tb.String(); len(got) > 24 || got[len(got)-1] != '\n' {
		t.Fatalf("tail not trimmed to whole lines: %q", got)
	}
}

func TestMarkReadyStageFallback(t *testing.T) {
	// the engine declared "Ready ·" in its log but /v1/models reports a
	// different id — the stage fallback must still flip to ready
	s := NewService("http://127.0.0.1:1")
	pm := &ProcessManager{}
	pm.mu.Lock()
	pm.loadID, pm.status, pm.stage = "m", "starting", "starting"
	pm.mu.Unlock()
	s.mu.Lock()
	s.pm, s.online, s.model = pm, true, "other-id"
	s.mu.Unlock()
	pm.noteProgress("Ready · local/m · context 8K · http://127.0.0.1:1")
	s.markReady()
	if got := pm.Status(); got != "ready" {
		t.Fatalf("status = %q, want ready", got)
	}
}

func TestMarkReadyWaitsForMLXLoadCompletion(t *testing.T) {
	s := NewService("http://127.0.0.1:1")
	pm := &ProcessManager{}
	pm.mu.Lock()
	pm.loadID, pm.status, pm.curKind = "m", "starting", EngineMLXServe
	pm.mu.Unlock()
	s.mu.Lock()
	s.pm, s.online, s.model = pm, true, "m"
	s.mu.Unlock()

	s.markReady()
	if got := pm.Status(); got != "starting" {
		t.Fatalf("status = %q, want starting until /v1/load-model completes", got)
	}
}

// A crash after a successful load must start a new failure cycle: the
// supervisor keeps restarting (reaching a third run) instead of giving up
// on the second crash overall.
func TestRunResetsFailuresAfterReady(t *testing.T) {
	script := filepath.Join(t.TempDir(), "e.sh")
	os.WriteFile(script, []byte("#!/bin/sh\nsleep 0.2\nexit 1\n"), 0755)
	pm := &ProcessManager{svc: NewService("http://127.0.0.1:1"), status: "stopped"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	quit := make(chan struct{})
	go pm.run(script, nil, nil, make(chan struct{}), ctx, quit)
	restarts, seenFailed := 0, false
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		pm.mu.Lock()
		st := pm.status
		pm.mu.Unlock()
		switch st {
		case "starting":
			pm.SetReady()
			if seenFailed {
				restarts++
				seenFailed = false
			}
			if restarts >= 2 {
				return
			}
		case "failed":
			seenFailed = true
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("supervisor gave up on crashes that each followed a ready state")
}

func TestAutoLoad(t *testing.T) {
	s := NewService("http://127.0.0.1:1")
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.SetStore(st)
	if err := st.UpsertModel(store.Model{ID: "m1", Path: "/m1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "m2", Path: "/m2"}); err != nil {
		t.Fatal(err)
	}
	pm := s.pm

	if reason, retry := s.AutoLoad("nope"); reason != "unknown model" || retry {
		t.Fatalf("unknown: %q %v", reason, retry)
	}
	// stopped + known model: triggers a load (it fails fast here — no
	// binary path — but the in-flight flag must clear)
	if reason, retry := s.AutoLoad("m1"); reason != "model loading" || !retry {
		t.Fatalf("stopped known: %q %v", reason, retry)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.autoMu.Lock()
		busy := s.autoID != ""
		s.autoMu.Unlock()
		if !busy {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	// serving this model: the request can be proxied
	pm.mu.Lock()
	pm.status, pm.loadID = "ready", "m1"
	pm.mu.Unlock()
	if reason, retry := s.AutoLoad("m1"); reason != "" || retry {
		t.Fatalf("same model: %q %v", reason, retry)
	}
	// serving another model: limit 1 starts an on-demand switch and holds
	// the request until the requested model is ready/failed
	if reason, retry := s.AutoLoad("m2"); reason != "model loading" || !retry {
		t.Fatalf("different model must switch: %q %v", reason, retry)
	}
	// another model still starting: refuse without holding (no second
	// load queued behind the in-flight one)
	pm.mu.Lock()
	pm.status, pm.loadID = "starting", "m1"
	pm.mu.Unlock()
	if reason, retry := s.AutoLoad("m2"); !strings.Contains(reason, "another model is loading") || retry {
		t.Fatalf("starting other model: %q %v", reason, retry)
	}
}

func TestParseWarmSteps(t *testing.T) {
	if n, m, ok := parseWarmSteps("Warming up · 3 of 12 steps"); !ok || n != 3 || m != 12 {
		t.Fatalf("got %d %d %v", n, m, ok)
	}
	// the launcher's time prefix is stripped by noteProgress, not here
	if _, _, ok := parseWarmSteps("13:17:23 Warming up · 11 of 12 steps"); ok {
		t.Fatal("expected no parse on prefixed line")
	}
	if _, _, ok := parseWarmSteps("Warming up · x of y steps"); ok {
		t.Fatal("expected no parse")
	}
}

func TestWatchWarmStallRetries(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	// a free port: the load probe must not hit a real engine
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, free, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	s := NewService("http://127.0.0.1:" + free)
	s.SetStore(st)
	pm := s.pm

	// the engine prints one warmup step and then stalls forever; the
	// persistent-cache probe (serve … --model probe/probe) must exit at once
	// or its CombinedOutput would wait on the sleep
	wrapper := writeFakeRuntime(t, "case \"$*\" in *probe/probe*) echo probe; exit 0;; esac\necho '11:23:49 Warming up · 1 of 13 steps'\nsleep 300\n")
	if err := pm.SetBinaryPath(wrapper); err != nil {
		t.Fatal(err)
	}

	// shorten the watch so the test does not wait minutes
	oldWindow, oldTick, oldDelay := warmStallWindow, warmStallTick, warmStallRetryDelay
	warmStallWindow, warmStallTick, warmStallRetryDelay = 300*time.Millisecond, 50*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() {
		warmStallWindow, warmStallTick, warmStallRetryDelay = oldWindow, oldTick, oldDelay
	})

	var logs []string
	pm.SetLogSink(func(line string) { logs = append(logs, line) })

	if err := pm.LoadModel("m1"); err != nil {
		t.Fatal(err)
	}

	// the stall must trigger a retry: the engine is killed and relaunched
	// (a second "Warming up" line from the retry's engine)
	deadline := time.Now().Add(15 * time.Second)
	relaunched := false
	for time.Now().Before(deadline) {
		pm.mu.Lock()
		status := pm.status
		pm.mu.Unlock()
		if status == "stopped" || status == "failed" {
			break
		}
		for _, l := range logs {
			if strings.Contains(l, "retrying the load (1/") {
				relaunched = true
				break
			}
		}
		if relaunched {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !relaunched {
		t.Fatalf("warmup stall did not trigger a retry; logs=%v status=%q", logs, pm.Status())
	}
	pm.stop()
}

func TestWatchWarmStallGivesUpAfterMaxRetries(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, free, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	s := NewService("http://127.0.0.1:" + free)
	s.SetStore(st)
	pm := s.pm

	wrapper := writeFakeRuntime(t, "case \"$*\" in *probe/probe*) echo probe; exit 0;; esac\necho '11:23:49 Warming up · 1 of 13 steps'\nsleep 300\n")
	if err := pm.SetBinaryPath(wrapper); err != nil {
		t.Fatal(err)
	}

	oldWindow, oldTick, oldDelay := warmStallWindow, warmStallTick, warmStallRetryDelay
	warmStallWindow, warmStallTick, warmStallRetryDelay = 150*time.Millisecond, 30*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() {
		warmStallWindow, warmStallTick, warmStallRetryDelay = oldWindow, oldTick, oldDelay
	})

	var logs []string
	pm.SetLogSink(func(line string) { logs = append(logs, line) })

	if err := pm.LoadModel("m1"); err != nil {
		t.Fatal(err)
	}

	// after maxWarmStallRetries stalls the watch gives up: it logs the
	// give-up line and never retries again
	deadline := time.Now().Add(20 * time.Second)
	gaveUp := false
	for time.Now().Before(deadline) {
		for _, l := range logs {
			if strings.Contains(l, "giving up on the load") {
				gaveUp = true
				break
			}
		}
		if gaveUp {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !gaveUp {
		t.Fatalf("warmup stall never gave up after max retries; logs=%v", logs)
	}
	// no retry line beyond the allowed ones
	retries := 0
	for _, l := range logs {
		if strings.Contains(l, "retrying the load") {
			retries++
		}
	}
	if retries > maxWarmStallRetries {
		t.Fatalf("more retries (%d) than maxWarmStallRetries (%d)", retries, maxWarmStallRetries)
	}
	pm.stop()
}

func TestWatchWarmStallIgnoresUnannouncedWarmup(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertModel(store.Model{ID: "m1", Path: filepath.Join(t.TempDir(), "m1")}); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, free, _ := net.SplitHostPort(ln.Addr().String())
	ln.Close()
	s := NewService("http://127.0.0.1:" + free)
	s.SetStore(st)
	pm := s.pm

	// the engine never announces warmup steps (no "Warming up" line): a
	// slow start is the engine's business — the watch must not retry it
	wrapper := writeFakeRuntime(t, "case \"$*\" in *probe/probe*) echo probe; exit 0;; esac\necho '11:23:38 Loading · local/m1'\nsleep 300\n")
	if err := pm.SetBinaryPath(wrapper); err != nil {
		t.Fatal(err)
	}

	oldWindow, oldTick, oldDelay := warmStallWindow, warmStallTick, warmStallRetryDelay
	warmStallWindow, warmStallTick, warmStallRetryDelay = 150*time.Millisecond, 30*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() {
		warmStallWindow, warmStallTick, warmStallRetryDelay = oldWindow, oldTick, oldDelay
	})

	var logs []string
	pm.SetLogSink(func(line string) { logs = append(logs, line) })

	if err := pm.LoadModel("m1"); err != nil {
		t.Fatal(err)
	}

	// let several stall windows pass: no retry may fire
	time.Sleep(700 * time.Millisecond)
	for _, l := range logs {
		if strings.Contains(l, "retrying the load") || strings.Contains(l, "giving up on the load") {
			t.Fatalf("watch retried a load whose warmup never announced steps: %v", logs)
		}
	}
	pm.mu.Lock()
	status := pm.status
	pm.mu.Unlock()
	if status != "starting" {
		t.Fatalf("the untouched slow load changed status to %q", status)
	}
	pm.stop()
}

func TestRunPersistsEnginePID(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pm := &ProcessManager{svc: NewService("http://127.0.0.1:1"), st: st, status: "stopped"}
	script := filepath.Join(t.TempDir(), "e.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n"), 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pm.run(script, nil, nil, make(chan struct{}), ctx, make(chan struct{}))

	var pidStr string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pidStr, _ = st.GetSetting("engine_pid")
		if pidStr != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pidStr == "" {
		t.Fatal("engine_pid not persisted after the launcher started")
	}
	pm.stop()
	pid, _ := strconv.Atoi(pidStr)
	// the process dies, and the reference is cleared (stop clears it; the
	// supervisor's defer must not clobber a PID a newer run wrote)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && syscall.Kill(pid, 0) == nil {
		time.Sleep(20 * time.Millisecond)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Fatal("process still alive after stop")
	}
	if saved, _ := st.GetSetting("engine_pid"); saved != "" {
		t.Fatalf("engine_pid not cleared after stop: %q", saved)
	}
}

func TestRecoverRunningEngine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	script := filepath.Join(dir, "mlx-serve")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n"), 0755); err != nil {
		t.Fatal(err)
	}
	engine := exec.Command(script)
	engine.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Kill(-engine.Process.Pid, syscall.SIGKILL); _ = engine.Wait() }()

	_ = st.SetSetting("engine_pid", strconv.Itoa(engine.Process.Pid))
	_ = st.SetSetting("engine_model", "org/model")
	_ = st.SetSetting("engine_kind", "mlx-serve")
	s := NewService(srv.URL)
	s.SetStore(st)
	pm := s.pm
	pm.RecoverRunningEngine()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if pm.Status() == "ready" && pm.Serving() == "org/model" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if pm.Status() != "ready" || pm.Serving() != "org/model" {
		t.Fatalf("live engine not restored: status=%q model=%q", pm.Status(), pm.Serving())
	}
}

func TestRecoverRunningEngineClearsStaleMetadata(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SetSetting("engine_pid", "999999")
	_ = st.SetSetting("engine_model", "org/model")
	_ = st.SetSetting("engine_kind", "splash")
	pm := &ProcessManager{st: st}
	pm.RecoverRunningEngine()
	for _, key := range []string{"engine_pid", "engine_model", "engine_kind"} {
		if v, _ := st.GetSetting(key); v != "" {
			t.Fatalf("stale %s not cleared: %q", key, v)
		}
	}
}

func TestKillOrphanEngine(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	pm := &ProcessManager{st: st}

	// a live process that looks like the splash launcher: killed
	script := filepath.Join(dir, "splash")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30\n"), 0755); err != nil {
		t.Fatal(err)
	}
	orphan := exec.Command(script)
	orphan.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := orphan.Start(); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("engine_pid", strconv.Itoa(orphan.Process.Pid)); err != nil {
		t.Fatal(err)
	}
	// Wait reaps the orphan; it returns as soon as the SIGKILL lands (and
	// blocks for the full sleep if the kill was missed)
	reaped := make(chan struct{})
	go func() { _ = orphan.Wait(); close(reaped) }()
	pm.killOrphanEngine()
	select {
	case <-reaped:
	case <-time.After(3 * time.Second):
		t.Fatal("orphan still alive after killOrphanEngine")
	}
	if saved, _ := st.GetSetting("engine_pid"); saved != "" {
		t.Fatalf("engine_pid not cleared: %q", saved)
	}

	// an unrelated process holding the recycled PID: never killed
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer other.Process.Kill()
	if err := st.SetSetting("engine_pid", strconv.Itoa(other.Process.Pid)); err != nil {
		t.Fatal(err)
	}
	pm.killOrphanEngine()
	if err := syscall.Kill(other.Process.Pid, 0); err != nil {
		t.Fatal("killOrphanEngine killed an unrelated process")
	}
	if saved, _ := st.GetSetting("engine_pid"); saved != "" {
		t.Fatalf("stale pid not cleared: %q", saved)
	}

	// a dead pid: the reference is only cleared
	if err := st.SetSetting("engine_pid", "999999"); err != nil {
		t.Fatal(err)
	}
	pm.killOrphanEngine()
	if saved, _ := st.GetSetting("engine_pid"); saved != "" {
		t.Fatalf("dead pid not cleared: %q", saved)
	}
}

func TestNoteProgress(t *testing.T) {
	p := &ProcessManager{stage: "starting"}
	p.noteProgress("Loading · local/x")
	if got := p.LoadProgress().Stage; got != "loading" {
		t.Fatalf("stage = %q", got)
	}
	p.noteProgress("13:17:21 Weights loaded in 6.56 s.")
	if got := p.LoadProgress().Stage; got != "warming" {
		t.Fatalf("stage = %q", got)
	}
	p.noteProgress("13:17:23 Warming up · 5 of 12 steps")
	if lp := p.LoadProgress(); lp.Stage != "warming" || lp.Step != 5 || lp.Steps != 12 {
		t.Fatalf("got %+v", lp)
	}
	p.noteProgress("Ready · local/x · context 256K · http://127.0.0.1:8005")
	if got := p.LoadProgress().Stage; got != "ready" {
		t.Fatalf("stage = %q", got)
	}
	// unrelated lines must not change the stage
	p.noteProgress("Decode step costs of 1 lane ...")
	if got := p.LoadProgress().Stage; got != "ready" {
		t.Fatalf("stage changed to %q", got)
	}
}

func TestNoteProgressMLXServe(t *testing.T) {
	p := &ProcessManager{stage: "starting"}
	p.noteProgress("10:49:35 Server listening on http://127.0.0.1:8006")
	if lp := p.LoadProgress(); lp.Stage != "loading" || lp.Step != 1 || lp.Steps != 6 {
		t.Fatalf("listening progress = %+v", lp)
	}
	p.noteProgress("10:49:36 parsed tokenizer (12 MB) in 78ms")
	p.noteProgress("10:49:36 Loaded 2875 weights from 7 file(s)")
	p.noteProgress("10:49:42 Eval all weights, a layer at a time: 5472ms")
	p.noteProgress("10:49:46 ngram table warm: done, 11.9 GB in 3.9 s (page cache)")
	if lp := p.LoadProgress(); lp.Stage != "warming" || lp.Step != 5 || lp.Steps != 6 {
		t.Fatalf("warming progress = %+v", lp)
	}
}

func TestPinnedLlamaRunnerMissingUsesDefault(t *testing.T) {
	withEnginesRoot(t)
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// the default llama.cpp: installed and current
	if err := os.MkdirAll(filepath.Join(llamaCppEnginesRoot(), "b1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(llamaCppEnginesRoot(), "b1", "llama-server"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b1", filepath.Join(llamaCppEnginesRoot(), "current")); err != nil {
		t.Fatal(err)
	}
	s := NewService("http://127.0.0.1:8000")
	s.SetStore(st)
	pm := s.pm
	ovr := map[string]any{store.OverrideLlamaRunner: "official:b9999"}
	want := filepath.Join(llamaCppEnginesRoot(), "b1", "llama-server")
	if got := pm.engineBinPathFor(EngineLlamaCpp, ovr); got != want {
		t.Fatalf("pinned runner missing: got %q, want the default %q", got, want)
	}
}

func TestWatchReadyFailsSilentEngine(t *testing.T) {
	engine := exec.Command("sleep", "30")
	engine.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := engine.Start(); err != nil {
		t.Fatal(err)
	}
	reaped := make(chan struct{})
	go func() { _ = engine.Wait(); close(reaped) }()
	defer func() { _ = syscall.Kill(-engine.Process.Pid, syscall.SIGKILL) }()

	pm := &ProcessManager{status: "ready", curKind: EngineSplash, loadID: "m", cmd: engine}
	for i := 0; i < readyGrace-1; i++ {
		pm.watchReady(false)
	}
	if pm.Status() != "ready" {
		t.Fatalf("one missed poll window must not fail the engine: %s", pm.Status())
	}
	pm.watchReady(false)
	if pm.Status() != "failed" {
		t.Fatalf("a ready engine silent for %d ticks must fail, got %s", readyGrace, pm.Status())
	}
	select {
	case <-reaped:
	case <-time.After(3 * time.Second):
		t.Fatal("the silent engine was not killed")
	}
}
