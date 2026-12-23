package splash

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParsePlistShortVersion(t *testing.T) {
	plist := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>SplashManager</string>
	<key>CFBundleShortVersionString</key>
	<string>1.2.3</string>
</dict>
</plist>`)
	if got := parsePlistShortVersion(plist); got != "1.2.3" {
		t.Fatalf("short version: got %q, want 1.2.3", got)
	}
	if got := parsePlistShortVersion([]byte("<plist><dict/></plist>")); got != "" {
		t.Fatalf("missing key must read empty, got %q", got)
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.4", -1},
		{"1.10.0", "1.9.9", 1},
		{"v1.0.0", "1.0.0", 0},
		{"1.2.3", "1.2.3-beta", 1},
		{"1.2.3-beta", "1.2.3", -1},
		{"1.2", "1.2.0", 0},
		{"0.5.0", "1.0.0", -1},
		{"2.0.0", "1.9.9", 1},
	}
	for _, c := range cases {
		if got := compareSemver(c.a, c.b); got != c.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// latestReleaseServer fakes the GitHub latest-release API with the
// asset set the release workflow publishes.
func latestReleaseServer(t *testing.T, tag string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"tag_name": "` + tag + `",
			"html_url": "https://github.com/kvnxp/splashmanager/releases/tag/` + tag + `",
			"assets": [
				{"name": "SHA256SUMS", "browser_download_url": "https://example.test/SHA256SUMS"},
				{"name": "splashmanager-9.9.9-arm64.dmg", "browser_download_url": "https://example.test/app.dmg"},
				{"name": "splashmanager-9.9.9-arm64.zip", "browser_download_url": "https://example.test/app.zip"}
			]
		}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchLatestAppRelease(t *testing.T) {
	srv := latestReleaseServer(t, "v9.9.9")
	oldURL := latestReleaseURL
	latestReleaseURL = srv.URL + "/latest"
	defer func() { latestReleaseURL = oldURL }()

	rel, err := fetchLatestAppRelease()
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "9.9.9" {
		t.Fatalf("version: got %q", rel.Version)
	}
	if rel.ZipName != "splashmanager-9.9.9-arm64.zip" || rel.ZipURL != "https://example.test/app.zip" {
		t.Fatalf("zip asset: %+v", rel)
	}
	if rel.SumsURL != "https://example.test/SHA256SUMS" {
		t.Fatalf("sums asset: %+v", rel)
	}
	if !strings.HasSuffix(rel.HTMLURL, "/tag/v9.9.9") {
		t.Fatalf("html url: %q", rel.HTMLURL)
	}
}

func TestAppUpdateInfoNewer(t *testing.T) {
	srv := latestReleaseServer(t, "v1.2.0")
	oldURL, oldVer, oldWritable := latestReleaseURL, currentAppVersionFn, appBundleWritableFn
	latestReleaseURL = srv.URL + "/latest"
	currentAppVersionFn = func() string { return "1.0.0" }
	appBundleWritableFn = func() bool { return true }
	defer func() {
		latestReleaseURL, currentAppVersionFn, appBundleWritableFn = oldURL, oldVer, oldWritable
	}()

	// API{} is safe here: AppUpdateInfo only reads the stubbed probes.
	info, err := API{}.AppUpdateInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.Current != "1.0.0" || info.Latest != "1.2.0" || !info.Writable {
		t.Fatalf("update info: %+v", info)
	}
	if info.HTMLURL == "" {
		t.Fatal("newer release must carry the release URL")
	}

	// same version: no update offered
	currentAppVersionFn = func() string { return "1.2.0" }
	info, err = API{}.AppUpdateInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.Latest != "" {
		t.Fatalf("up-to-date must leave Latest empty, got %+v", info)
	}
}

func TestInstallAppUpdateRequiresBundle(t *testing.T) {
	// the test binary does not live in a .app bundle
	if _, ok := ownAppBundle(); ok {
		t.Skip("running from an app bundle")
	}
	if err := (API{}).InstallAppUpdate(); err == nil {
		t.Fatal("install outside a bundle must error synchronously")
	}
}
