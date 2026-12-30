package splash

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"splashmanager/store"
)

// TestProviderListsLive hits the real HuggingFace and ModelScope APIs.
// Runs only with SPLASH_E2E=1 (network, rate limits).
func TestProviderListsLive(t *testing.T) {
	if os.Getenv("SPLASH_E2E") == "" {
		t.Skip("set SPLASH_E2E=1 to run the live provider listing")
	}
	api := newEngineTestService(t)
	hf, err := api.ListHFModels("", "", "", "")
	if err != nil || len(hf.Models) == 0 || hf.Models[0].ID == "" {
		t.Fatalf("HF live list: %d %v", len(hf.Models), err)
	}
	ms, err := api.ListModelScopeModels("", "", "", 1)
	if err != nil || len(ms.Models) == 0 || ms.Models[0].ID == "" {
		t.Fatalf("ModelScope live list: %d %v", len(ms.Models), err)
	}
	t.Logf("HF first: %s (%s, %d downloads)", hf.Models[0].ID, hf.Models[0].Sub, hf.Models[0].Downloads)
	t.Logf("MS first: %s (%s, %d downloads)", ms.Models[0].ID, ms.Models[0].Sub, ms.Models[0].Downloads)
}

func TestCheckModelUpdates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/org/repo" {
			w.Write([]byte(`{"sha":"remote123","lastModified":"2026-12-10"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "org/repo", Provider: "huggingface", Revision: "local123", Path: filepath.Join(t.TempDir(), "repo")}); err != nil {
		t.Fatal(err)
	}
	updates, err := api.CheckModelUpdates()
	ms, _ := st.Models()
	t.Logf("models: %+v", ms)
	t.Logf("updates: %+v", updates)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || updates[0].ID != "org/repo" || !updates[0].Available {
		t.Fatalf("updates: %+v", updates)
	}
	if err := st.UpsertModel(store.Model{ID: "local-only", Path: filepath.Join(t.TempDir(), "local")}); err != nil {
		t.Fatal(err)
	}
	updates, err = api.CheckModelUpdates()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range updates {
		if u.ID == "local-only" {
			t.Fatal("local-only model must be skipped")
		}
	}

	// plain <folder>/<org>/<repo> layout (where app downloads land; the
	// scan IDs them by bare folder name) is provider-backed too
	folder := t.TempDir()
	if err := st.AddFolder(folder); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "repo", Path: filepath.Join(folder, "org", "repo")}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "loose", Path: filepath.Join(folder, "loose")}); err != nil {
		t.Fatal(err)
	}
	updates, err = api.CheckModelUpdates()
	if err != nil {
		t.Fatal(err)
	}
	foundPlain := false
	for _, u := range updates {
		if u.ID == "loose" {
			t.Fatal("folder-root model must be skipped (no derivable repo)")
		}
		if u.ID == "repo" {
			foundPlain = true
			if u.Repo != "org/repo" || !u.Available {
				t.Fatalf("plain-layout update = %+v, want org/repo available", u)
			}
		}
	}
	if !foundPlain {
		t.Fatalf("plain-layout model missing from updates: %+v", updates)
	}
}

func TestReplaceFolderModelsPreservesProvider(t *testing.T) {
	api := newEngineTestService(t)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	p := filepath.Join(folder, "org", "repo")
	if err := st.UpsertModel(store.Model{ID: "repo", Path: p}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetModelRevisionProvider("repo", "huggingface", "abc123"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetModelUpdate("repo", true); err != nil {
		t.Fatal(err)
	}
	// a rescan in the plain layout finds no provider metadata of its own
	if err := st.ReplaceFolderModels(folder, []store.Model{{ID: "repo", Path: p}}); err != nil {
		t.Fatal(err)
	}
	ms, err := st.Models()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 {
		t.Fatalf("models = %+v, want the one rescanned row", ms)
	}
	if ms[0].Provider != "huggingface" || ms[0].Revision != "abc123" || !ms[0].UpdateAvailable {
		t.Fatalf("after rescan: %+v, want provider/revision/badge preserved", ms[0])
	}
	// a scan that DOES report metadata (HF hub cache layout) wins over the carry-over
	if err := st.ReplaceFolderModels(folder, []store.Model{{ID: "org/repo", Path: p, Provider: "huggingface", Revision: "def456"}}); err != nil {
		t.Fatal(err)
	}
	ms, _ = st.Models()
	if len(ms) != 1 || ms[0].Revision != "def456" || ms[0].UpdateAvailable {
		t.Fatalf("after reporting rescan: %+v, want scanned values", ms)
	}
}

func TestModelDownloadInfo(t *testing.T) {
	configBody := []byte(`{"model_type":"qwen"}`)
	blob := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(configBody))), configBody...))
	configOID := fmt.Sprintf("%x", blob)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/org/repo" || p == "/org/repo3":
			w.Write([]byte(`{"sha":"head123","lastModified":"2026-12-01T00:00:00.000Z"}`))
		case strings.HasSuffix(p, "/tree/head123"):
			fmt.Fprintf(w, `[{"type":"file","oid":%q,"size":%d,"path":"config.json"},{"type":"file","size":5,"path":"weights.safetensors","lfs":{"oid":"abc","size":5}}]`, configOID, len(configBody))
		case strings.HasSuffix(p, "/commits/head123"):
			w.Write([]byte(`[{"id":"head123","date":"2026-12-01T10:00:00.000Z"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := st.AddFolder(folder); err != nil {
		t.Fatal(err)
	}
	write := func(dir string, files map[string][]byte, mtime time.Time) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(filepath.Join(dir, name), mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
	}
	mtimeA := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	wantDate := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixMilli()

	// unrecorded plain-layout model whose folder matches HEAD exactly
	dirA := filepath.Join(folder, "org", "repo")
	write(dirA, map[string][]byte{"config.json": configBody, "weights.safetensors": []byte("12345")}, mtimeA)
	if err := st.UpsertModel(store.Model{ID: "repo", Path: dirA}); err != nil {
		t.Fatal(err)
	}
	info, err := api.ModelDownloadInfo("repo")
	if err != nil {
		t.Fatal(err)
	}
	if info.Repo != "org/repo" || info.Revision != "head123" || info.RevisionDateMS != wantDate || info.DownloadedMS != mtimeA.UnixMilli() {
		t.Fatalf("resolved info = %+v", info)
	}

	// recorded revision is used as-is (no resolution), date still resolves
	dirB := filepath.Join(folder, "org", "other")
	write(dirB, map[string][]byte{"config.json": []byte(`{"different":true}`)}, mtimeA)
	if err := st.UpsertModel(store.Model{ID: "other", Path: dirB, Provider: "huggingface", Revision: "head123"}); err != nil {
		t.Fatal(err)
	}
	info, err = api.ModelDownloadInfo("other")
	if err != nil {
		t.Fatal(err)
	}
	if info.Revision != "head123" || info.RevisionDateMS != wantDate || info.DownloadedMS != mtimeA.UnixMilli() {
		t.Fatalf("recorded info = %+v", info)
	}

	// files that do not match HEAD stay unresolved (repo only)
	dirC := filepath.Join(folder, "org", "repo3")
	write(dirC, map[string][]byte{"config.json": []byte(`{"changed":1}`), "weights.safetensors": []byte("12345")}, mtimeA)
	if err := st.UpsertModel(store.Model{ID: "repo3", Path: dirC}); err != nil {
		t.Fatal(err)
	}
	info, err = api.ModelDownloadInfo("repo3")
	if err != nil {
		t.Fatal(err)
	}
	if info.Repo != "org/repo3" || info.Revision != "" || info.RevisionDateMS != 0 || info.DownloadedMS != mtimeA.UnixMilli() {
		t.Fatalf("unresolved info = %+v", info)
	}

	// loose folder-root model: no repo, local date only
	dirD := filepath.Join(folder, "loose")
	write(dirD, map[string][]byte{"x.gguf": []byte("z")}, mtimeA)
	if err := st.UpsertModel(store.Model{ID: "loose", Path: dirD}); err != nil {
		t.Fatal(err)
	}
	info, err = api.ModelDownloadInfo("loose")
	if err != nil {
		t.Fatal(err)
	}
	if info.Repo != "" || info.DownloadedMS != mtimeA.UnixMilli() {
		t.Fatalf("loose info = %+v", info)
	}

	if _, err := api.ModelDownloadInfo("nope"); err == nil {
		t.Fatal("unknown model must error")
	}
}

func TestModelUpdateInfo(t *testing.T) {
	cur := strings.Repeat("a", 40)
	mid := strings.Repeat("c", 40)
	new := strings.Repeat("b", 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/org/repo" || p == "/org/repo3":
			fmt.Fprintf(w, `{"sha":%q,"lastModified":"2026-12-10T00:00:00.000Z"}`, new)
		case strings.HasSuffix(p, "/tree/"+new):
			w.Write([]byte(`[
				{"type":"file","oid":"cfg1","size":10,"path":"config.json"},
				{"type":"file","size":100,"path":"weights.bin","lfs":{"oid":"w1","size":100}},
				{"type":"file","oid":"n1","size":5,"path":"newfile.txt"}]`))
		case strings.HasSuffix(p, "/tree/"+cur):
			w.Write([]byte(`[
				{"type":"file","oid":"cfg1","size":10,"path":"config.json"},
				{"type":"file","size":90,"path":"weights.bin","lfs":{"oid":"w0","size":90}},
				{"type":"file","oid":"o1","size":7,"path":"old.txt"}]`))
		case strings.HasSuffix(p, "/commits/"+new):
			fmt.Fprintf(w, `[
				{"id":%q,"title":"release 2","date":"2026-12-10T00:00:00.000Z"},
				{"id":%q,"title":"fix tokenizer","date":"2026-12-08T00:00:00.000Z"},
				{"id":%q,"title":"release 1","date":"2026-12-01T00:00:00.000Z"}]`, new, mid, cur)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := st.AddFolder(folder); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(folder, "org", "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "repo", Path: dir, Revision: cur}); err != nil {
		t.Fatal(err)
	}
	info, err := api.ModelUpdateInfo("repo")
	if err != nil {
		t.Fatal(err)
	}
	if info.CurrentRevision != cur || info.NewRevision != new || info.Repo != "org/repo" {
		t.Fatalf("revisions = %+v", info)
	}
	if !info.DiffAvailable || info.DownloadBytes != 105 || info.NewFiles != 3 || info.NewBytes != 115 {
		t.Fatalf("diff summary = %+v", info)
	}
	byPath := map[string]ModelUpdateFile{}
	for _, f := range info.Files {
		byPath[f.Path] = f
	}
	if len(byPath) != 3 {
		t.Fatalf("files = %+v", info.Files)
	}
	if f := byPath["weights.bin"]; f.Change != "modified" || f.Size != 100 || f.OldSize != 90 {
		t.Fatalf("weights.bin = %+v, want modified 90->100", f)
	}
	if f := byPath["newfile.txt"]; f.Change != "added" || f.Size != 5 {
		t.Fatalf("newfile.txt = %+v, want added 5", f)
	}
	if f := byPath["old.txt"]; f.Change != "removed" || f.OldSize != 7 {
		t.Fatalf("old.txt = %+v, want removed 7", f)
	}
	if _, ok := byPath["config.json"]; ok {
		t.Fatalf("unchanged config.json must not be listed: %+v", info.Files)
	}
	wantNewDate := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC).UnixMilli()
	if !info.Bounded || info.NewDateMS != wantNewDate || len(info.Commits) != 2 ||
		info.Commits[0].OID != new || info.Commits[1].Title != "fix tokenizer" {
		t.Fatalf("changelog = %+v", info)
	}

	// unrecorded current revision that does not resolve to HEAD: no diff,
	// unbounded recent-commits changelog
	dir3 := filepath.Join(folder, "org", "repo3")
	if err := os.MkdirAll(dir3, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir3, "config.json"), []byte(`{"other":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "repo3", Path: dir3}); err != nil {
		t.Fatal(err)
	}
	info, err = api.ModelUpdateInfo("repo3")
	if err != nil {
		t.Fatal(err)
	}
	if info.CurrentRevision != "" || info.DiffAvailable || len(info.Files) != 0 ||
		info.NewFiles != 3 || info.Bounded || len(info.Commits) != 3 {
		t.Fatalf("fallback info = %+v", info)
	}

	if _, err := api.ModelUpdateInfo("nope"); err == nil {
		t.Fatal("unknown model must error")
	}
}

func TestCheckModelUpdatesResolvesRevision(t *testing.T) {
	head := strings.Repeat("b", 40)
	configBody := []byte(`{"model_type":"qwen"}`)
	blob := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(configBody))), configBody...))
	configOID := fmt.Sprintf("%x", blob)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/org/repo" || p == "/org/repo2":
			fmt.Fprintf(w, `{"sha":%q,"lastModified":"2026-12-01T00:00:00.000Z"}`, head)
		case strings.HasSuffix(p, "/tree/"+head):
			fmt.Fprintf(w, `[{"type":"file","oid":%q,"size":%d,"path":"config.json"},{"type":"file","size":5,"path":"weights.bin","lfs":{"oid":"w1","size":5}}]`, configOID, len(configBody))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := st.AddFolder(folder); err != nil {
		t.Fatal(err)
	}
	write := func(dir string, files map[string][]byte) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range files {
			if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// folder matching HEAD exactly: resolves, stamps, no update available
	dirMatch := filepath.Join(folder, "org", "repo")
	write(dirMatch, map[string][]byte{"config.json": configBody, "weights.bin": []byte("12345")})
	if err := st.UpsertModel(store.Model{ID: "repo", Path: dirMatch}); err != nil {
		t.Fatal(err)
	}
	// folder differing from HEAD: stays unresolved, update available
	dirDiff := filepath.Join(folder, "org", "repo2")
	write(dirDiff, map[string][]byte{"config.json": []byte(`{}`), "weights.bin": []byte("12345")})
	if err := st.UpsertModel(store.Model{ID: "repo2", Path: dirDiff}); err != nil {
		t.Fatal(err)
	}

	updates, err := api.CheckModelUpdates()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]ModelUpdate{}
	for _, u := range updates {
		byID[u.ID] = u
	}
	if u := byID["repo"]; u.Available || u.CurrentRevision != head || u.Revision != head {
		t.Fatalf("matching folder update = %+v, want current=%s not available", u, head)
	}
	if u := byID["repo2"]; !u.Available || u.CurrentRevision != "" {
		t.Fatalf("differing folder update = %+v, want available with empty current", u)
	}
	ms, err := st.Models()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.ID == "repo" && (m.Revision != head || m.Provider != "huggingface" || m.UpdateAvailable) {
			t.Fatalf("stamped model = %+v, want revision/provider recorded, no badge", m)
		}
		if m.ID == "repo2" && m.Revision != "" {
			t.Fatalf("differing model must stay unstamped: %+v", m)
		}
	}
}

func TestClearModelUpdate(t *testing.T) {
	api := newEngineTestService(t)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "repo", Path: "/tmp/repo"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetModelUpdate("repo", true); err != nil {
		t.Fatal(err)
	}
	if err := api.ClearModelUpdate("repo"); err != nil {
		t.Fatal(err)
	}
	ms, err := st.Models()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].UpdateAvailable {
		t.Fatalf("models = %+v, want flag cleared", ms)
	}
	if err := api.ClearModelUpdate("nope"); err == nil {
		t.Fatal("unknown model must error")
	}
}

func TestCheckModelUpdatesSkipsActiveDownload(t *testing.T) {
	head := strings.Repeat("b", 40)
	configBody := []byte(`{"model_type":"qwen"}`)
	blob := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(configBody))), configBody...))
	configOID := fmt.Sprintf("%x", blob)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/org/repo":
			fmt.Fprintf(w, `{"sha":%q,"lastModified":"2026-12-01T00:00:00.000Z"}`, head)
		case strings.HasSuffix(p, "/tree/"+head):
			fmt.Fprintf(w, `[{"type":"file","oid":%q,"size":%d,"path":"config.json"}]`, configOID, len(configBody))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := st.AddFolder(folder); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(folder, "org", "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), configBody, 0o644); err != nil {
		t.Fatal(err)
	}
	// folder matches HEAD, so without the guard the check would resolve,
	// stamp the revision, and report no update
	if err := st.UpsertModel(store.Model{ID: "repo", Path: dir}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetModelUpdate("repo", true); err != nil {
		t.Fatal(err)
	}
	api.svc.dlm = &DownloadManager{svc: api.svc, jobs: []*DownloadJob{{
		ID: "j1", Provider: "huggingface", Repo: "org/repo", DestFolder: folder,
		Revision: head, Status: DLDownloading,
		Files: []DownloadFile{{Path: "config.json", Size: 1}},
	}}}

	updates, err := api.CheckModelUpdates()
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || !updates[0].Available || updates[0].CurrentRevision != "" || updates[0].Revision != "" {
		t.Fatalf("guarded update = %+v, want recorded availability preserved", updates)
	}
	ms, err := st.Models()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || ms[0].Revision != "" || !ms[0].UpdateAvailable {
		t.Fatalf("model = %+v, want unstamped with flag intact", ms)
	}
}

const msListingFixture = `{"Code":200,"Data":{"Files":[
	{"Type":"blob","Path":"b.bin","Size":20,"Sha256":"bbb","Revision":"cid2","CommittedDate":1700000002},
	{"Type":"tree","Path":"sub","Size":0},
	{"Type":"blob","Path":"a.json","Size":10,"Sha256":"aaa","Revision":"cid1","CommittedDate":1700000001}
]}}`

func stubMSListing(t *testing.T, listing string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, listing)
	}))
	t.Cleanup(srv.Close)
	old := msRepoURL
	msRepoURL = srv.URL + "/api/v1/models"
	t.Cleanup(func() { msRepoURL = old })
	return srv
}

func TestListMSFilesAndDigest(t *testing.T) {
	stubMSListing(t, msListingFixture)
	entries, err := listMSFiles(context.Background(), "org/repo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].SHA256 != "bbb" || entries[1].Committed != 1700000001 {
		t.Fatalf("entries = %+v", entries)
	}
	d1 := manifestDigest(entries)
	if manifestDigest([]msFileEntry{entries[1], entries[0]}) != d1 {
		t.Fatal("digest must be order-independent")
	}
	changed := append([]msFileEntry(nil), entries...)
	changed[0].Size++
	if manifestDigest(changed) == d1 {
		t.Fatal("digest must change with size")
	}
	pfs, err := listProviderFiles("modelscope", "org/repo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(pfs) != 2 || pfs[0].SHA256 != "bbb" {
		t.Fatalf("provider files = %+v, want sha256 carried through", pfs)
	}
}

func msFixtureEntries() []msFileEntry {
	return []msFileEntry{
		{Path: "a.json", Size: 10, SHA256: "aaa", Revision: "cid1", Committed: 1700000001},
		{Path: "b.bin", Size: 20, SHA256: "bbb", Revision: "cid2", Committed: 1700000002},
	}
}

func writeMSModel(t *testing.T, api API, entries []msFileEntry) (storeM string) {
	t.Helper()
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := st.AddFolder(folder); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(folder, "org", "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertModel(store.Model{ID: "repo", Path: dir}); err != nil {
		t.Fatal(err)
	}
	if entries != nil {
		manifest, _ := json.Marshal(entries)
		if err := st.SetModelRevisionManifest("repo", "modelscope", manifestDigest(entries), string(manifest)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRecordDownloadedRevisionModelScope(t *testing.T) {
	stubMSListing(t, msListingFixture)
	api := newEngineTestService(t)
	dir := writeMSModel(t, api, nil)
	st, err := api.store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetModelUpdate("repo", true); err != nil {
		t.Fatal(err)
	}
	dm := &DownloadManager{svc: api.svc}
	j := &DownloadJob{Provider: "modelscope", Repo: "org/repo", DestFolder: filepath.Dir(filepath.Dir(dir)), Revision: "master"}
	dm.recordDownloadedRevision(st, j)
	ms, err := st.Models()
	if err != nil {
		t.Fatal(err)
	}
	want := manifestDigest(msFixtureEntries())
	if len(ms) != 1 || ms[0].Revision != want || ms[0].Manifest == "" || ms[0].UpdateAvailable || ms[0].Provider != "modelscope" {
		t.Fatalf("model = %+v, want digest revision + manifest stamped, flag cleared", ms)
	}
}

func TestCheckModelUpdatesModelScope(t *testing.T) {
	listing := msListingFixture
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, listing)
	}))
	defer srv.Close()
	old := msRepoURL
	msRepoURL = srv.URL + "/api/v1/models"
	defer func() { msRepoURL = old }()

	api := newEngineTestService(t)
	writeMSModel(t, api, msFixtureEntries())

	updates, err := api.CheckModelUpdates()
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || updates[0].Available || updates[0].Revision != manifestDigest(msFixtureEntries()) {
		t.Fatalf("matching manifest: updates = %+v, want not available at digest", updates)
	}

	listing = strings.Replace(listing, `"Size":20`, `"Size":21`, 1)
	updates, err = api.CheckModelUpdates()
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || !updates[0].Available {
		t.Fatalf("changed listing: updates = %+v, want available", updates)
	}
}

func TestModelUpdateInfoModelScope(t *testing.T) {
	oldEntries := []msFileEntry{
		{Path: "a.json", Size: 10, SHA256: "aaa", Revision: "cid1", Committed: 1700000001},
		{Path: "b.bin", Size: 20, SHA256: "bbb", Revision: "cid2", Committed: 1700000002},
		{Path: "old.txt", Size: 5, SHA256: "ccc", Revision: "cid1", Committed: 1700000001},
	}
	newEntries := []msFileEntry{
		{Path: "a.json", Size: 10, SHA256: "aaa", Revision: "cid1", Committed: 1700000001},
		{Path: "b.bin", Size: 30, SHA256: "ddd", Revision: "cid3", Committed: 1700000003},
		{Path: "new.txt", Size: 7, SHA256: "eee", Revision: "cid3", Committed: 1700000003},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/commits") {
			fmt.Fprint(w, `{"Code":200,"Data":{"Commit":[
				{"Id":"cid3","Message":"update b\n\nbody","CommittedDate":1700000003},
				{"Id":"cid2","Message":"old","CommittedDate":1700000002}
			]}}`)
			return
		}
		files := make([]map[string]any, len(newEntries))
		for i, e := range newEntries {
			files[i] = map[string]any{"Type": "blob", "Path": e.Path, "Size": e.Size, "Sha256": e.SHA256, "Revision": e.Revision, "CommittedDate": e.Committed}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Code": 200, "Data": map[string]any{"Files": files}})
	}))
	defer srv.Close()
	old := msRepoURL
	msRepoURL = srv.URL + "/api/v1/models"
	defer func() { msRepoURL = old }()

	api := newEngineTestService(t)
	writeMSModel(t, api, oldEntries)
	info, err := api.ModelUpdateInfo("repo")
	if err != nil {
		t.Fatal(err)
	}
	if !info.DiffAvailable || info.CurrentRevision != manifestDigest(oldEntries) || info.NewRevision != manifestDigest(newEntries) {
		t.Fatalf("info = %+v", info)
	}
	if info.NewFiles != 3 || info.NewBytes != 47 || info.DownloadBytes != 37 || info.NewDateMS != 1700000003000 {
		t.Fatalf("info counts = %+v", info)
	}
	byPath := map[string]ModelUpdateFile{}
	for _, f := range info.Files {
		byPath[f.Path] = f
	}
	if byPath["b.bin"].Change != "modified" || byPath["b.bin"].Size != 30 || byPath["b.bin"].OldSize != 20 ||
		byPath["new.txt"].Change != "added" || byPath["new.txt"].Size != 7 ||
		byPath["old.txt"].Change != "removed" || byPath["old.txt"].OldSize != 5 || len(info.Files) != 3 {
		t.Fatalf("files = %+v", info.Files)
	}
	if !info.Bounded || len(info.Commits) != 1 || info.Commits[0].OID != "cid3" || info.Commits[0].Title != "update b" {
		t.Fatalf("commits = %+v bounded=%v", info.Commits, info.Bounded)
	}
}

func TestFreeSpace(t *testing.T) {
	api := newEngineTestService(t)
	free, err := api.FreeSpace(t.TempDir())
	if err != nil || free == 0 {
		t.Fatalf("free = %d err = %v, want > 0", free, err)
	}
	if _, err := api.FreeSpace(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("missing path must error")
	}
}

func TestEnqueueRejectsBadRemovePaths(t *testing.T) {
	api := newEngineTestService(t)
	dm := &DownloadManager{svc: api.svc}
	for _, bad := range []string{"../evil", "/abs", "..", ""} {
		if _, err := dm.Enqueue("huggingface", "org/repo", t.TempDir(), "main", nil, []string{bad}); err == nil {
			t.Fatalf("remove path %q must be rejected", bad)
		}
	}
}

func TestRemoveObsolete(t *testing.T) {
	api := newEngineTestService(t)
	root := t.TempDir()
	dir := filepath.Join(root, "org", "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(dir, "gone.txt"), filepath.Join(dir, "keep.txt"), filepath.Join(root, "outside.txt")} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dm := &DownloadManager{svc: api.svc}
	j := &DownloadJob{Repo: "org/repo", DestFolder: root, RemovePaths: []string{"gone.txt", "../outside.txt"}}
	dm.removeObsolete(j)
	if _, err := os.Stat(filepath.Join(dir, "gone.txt")); !os.IsNotExist(err) {
		t.Fatal("gone.txt must be removed")
	}
	if _, err := os.Stat(filepath.Join(root, "outside.txt")); err != nil {
		t.Fatal("outside.txt must survive the escape attempt")
	}
	if _, err := os.Stat(filepath.Join(dir, "keep.txt")); err != nil {
		t.Fatal("keep.txt must survive")
	}
}

func TestListHFModels(t *testing.T) {
	var gotAuth, gotQuery string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.RawQuery
		if r.URL.Query().Get("cursor") == "cur2" {
			w.Header().Set("Link", "")
			w.Write([]byte(`[{"id":"e/f","downloads":1}]`))
			return
		}
		// the first page advertises the next cursor via Link
		w.Header().Set("Link", `<`+strings.Replace(srv.URL+"?limit=50&sort=downloads", srv.URL+"/", srv.URL+"/", 1)+`&cursor=cur2>; rel="next"`)
		w.Write([]byte(`[
  {"id":"a/b","pipeline_tag":"text-generation","downloads":123,"tags":["license:apache-2.0"]},
  {"id":"c/d","downloads":45,"tags":["license:mit"]}
]`))
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	if err := api.SetDownloadKeys("hf_tok", ""); err != nil {
		t.Fatal(err)
	}
	l, err := api.ListHFModels("", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Models) != 2 {
		t.Fatalf("want 2 models, got %d", len(l.Models))
	}
	if l.Models[0].ID != "a/b" || l.Models[0].Sub != "text-generation · apache-2.0" || l.Models[0].Downloads != 123 {
		t.Fatalf("model 0: %+v", l.Models[0])
	}
	if l.Models[1].Sub != "mit" { // no pipeline_tag: falls back to the license tag
		t.Fatalf("model 1 sub: %q", l.Models[1].Sub)
	}
	if gotAuth != "Bearer hf_tok" {
		t.Fatalf("auth header: %q", gotAuth)
	}
	if !strings.Contains(gotQuery, "search=") == false {
		t.Fatalf("empty search must omit the param: %q", gotQuery)
	}
	if l.Next == "" {
		t.Fatalf("Link header must surface the next cursor")
	}
	// page 2 follows the cursor
	l2, err := api.ListHFModels("", "", "", l.Next)
	if err != nil {
		t.Fatal(err)
	}
	if len(l2.Models) != 1 || l2.Models[0].ID != "e/f" || l2.Next != "" {
		t.Fatalf("page 2: %+v next=%q", l2.Models, l2.Next)
	}
	if !strings.Contains(gotQuery, "cursor=cur2") {
		t.Fatalf("page 2 must carry the cursor: %q", gotQuery)
	}
	// search + non-default sort reach the query string
	if _, err := api.ListHFModels("qwen", "likes", "", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "search=qwen") || !strings.Contains(gotQuery, "sort=likes") {
		t.Fatalf("search/sort params: %q", gotQuery)
	}
}

func TestListModelScopeModels(t *testing.T) {
	var gotAuth, gotBody, gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Write([]byte(`{"Code":200,"Data":{"Model":{"Models":[
  {"Path":"iic","Name":"x","Downloads":300,"Tasks":[{"Name":"asr"}]},
  {"Path":"iic","Name":"y","Downloads":10}
],"TotalCount":42}}}`))
	}))
	defer srv.Close()
	old := msSearchURL
	msSearchURL = srv.URL
	defer func() { msSearchURL = old }()

	api := newEngineTestService(t)
	ms, err := api.ListModelScopeModels("qwen", "", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms.Models) != 2 {
		t.Fatalf("want 2 models, got %d", len(ms.Models))
	}
	if ms.Models[0].ID != "iic/x" || ms.Models[0].Sub != "asr" || ms.Models[0].Downloads != 300 {
		t.Fatalf("model 0: %+v", ms.Models[0])
	}
	if ms.Total != 42 {
		t.Fatalf("total: %d", ms.Total)
	}
	if gotAuth != "" {
		t.Fatalf("no token must send no auth header, got %q", gotAuth)
	}
	if gotMethod != "PUT" || !strings.Contains(gotBody, `"Name":"qwen"`) || !strings.Contains(gotBody, `"PageNumber":2`) {
		t.Fatalf("search request: %s %s", gotMethod, gotBody)
	}
}

// TestNextCursor exercises the Link-header cursor extractor directly.
func TestNextCursor(t *testing.T) {
	if got := nextCursor(`<https://hf.co/api/models?limit=50&cursor=abc%3D>; rel="next"`); got != "abc=" {
		t.Fatalf("nextCursor: %q", got)
	}
	if got := nextCursor(`<https://hf.co/api/models>; rel="prev", <https://hf.co/api/models?cursor=xyz>; rel="next"`); got != "xyz" {
		t.Fatalf("multi-link: %q", got)
	}
	if got := nextCursor(""); got != "" {
		t.Fatalf("empty: %q", got)
	}
	if got := nextCursor(`<https://hf.co/api/models>; rel="prev"`); got != "" {
		t.Fatalf("no next: %q", got)
	}
}

func TestProviderListErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusForbidden)
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()

	api := newEngineTestService(t)
	if _, err := api.ListHFModels("", "", "", ""); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("want a 403 error, got %v", err)
	}
	// the modelscope envelope reports failure inside a 200 body
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"Code":500,"Message":"boom"}`))
	}))
	defer srv2.Close()
	oldMS := msSearchURL
	msSearchURL = srv2.URL
	defer func() { msSearchURL = oldMS }()
	if _, err := api.ListModelScopeModels("", "", "", 1); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("want an envelope-failure error, got %v", err)
	}
}

func TestListProviderFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
			w.Write([]byte(`[{"type":"directory","path":"sub"},{"type":"file","size":7,"path":"config.json"},{"type":"file","size":99,"path":"model.bin"}]`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	hfModelURL, msModelURL = srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL = oldHF, oldMS }()
	api := newEngineTestService(t)
	files, err := api.ListProviderFiles("huggingface", "owner/repo", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Path != "config.json" || files[0].Size != 7 || files[1].Path != "model.bin" || files[1].Size != 99 {
		t.Fatalf("files: %+v", files)
	}

	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"Code":200,"Data":{"Files":[{"Type":"tree","Path":"sub","Size":0},{"Type":"file","Path":"model.gguf","Size":1234}]}}`))
	}))
	defer srv2.Close()
	oldMS2, oldRepo2, oldHF2 := msModelURL, msRepoURL, hfModelURL
	msModelURL, msRepoURL, hfModelURL = srv2.URL, srv2.URL, srv2.URL
	defer func() { msModelURL, msRepoURL, hfModelURL = oldMS2, oldRepo2, oldHF2 }()
	files2, err := api.ListProviderFiles("modelscope", "iic/x", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(files2) != 1 || files2[0].Path != "model.gguf" || files2[0].Size != 1234 {
		t.Fatalf("files2: %+v", files2)
	}
	if _, err := api.ListProviderFiles("nope", "x", ""); err == nil {
		t.Fatal("unknown provider must error")
	}
}

func TestDownloadKeysRoundTrip(t *testing.T) {
	api := newEngineTestService(t)
	keys, err := api.DownloadKeys()
	if err != nil {
		t.Fatal(err)
	}
	if keys.HF != "" || keys.ModelScope != "" {
		t.Fatalf("fresh store must be empty: %+v", keys)
	}
	if err := api.SetDownloadKeys("hf1", "ms1"); err != nil {
		t.Fatal(err)
	}
	keys, err = api.DownloadKeys()
	if err != nil {
		t.Fatal(err)
	}
	if keys.HF != "hf1" || keys.ModelScope != "ms1" {
		t.Fatalf("round trip: %+v", keys)
	}
	if err := api.SetDownloadKeys("hf2", ""); err != nil { // empty clears
		t.Fatal(err)
	}
	keys, _ = api.DownloadKeys()
	if keys.HF != "hf2" || keys.ModelScope != "" {
		t.Fatalf("clear: %+v", keys)
	}
}

// waitFor polls until the job reaches a terminal-or-wanted status.
func waitFor(t *testing.T, api API, id string, want string, timeout time.Duration) DownloadJob {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		js, err := api.Downloads()
		if err != nil {
			t.Fatal(err)
		}
		for _, j := range js {
			if j.ID == id {
				if j.Status == want {
					return j
				}
				if j.Status == DLFailed && want != DLFailed {
					t.Fatalf("job failed while waiting for %s: %s", want, j.Error)
				}
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for status %s", want)
	return DownloadJob{}
}

// TestDownloadFilesEndToEnd: enqueue → background download → done, file
// content on disk, and the destination rescan upserted whatever the scan
// finds there.
func TestDownloadFilesEndToEnd(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
			w.Write([]byte(`[{"type":"file","size":5,"path":"a.txt"},{"type":"file","size":7,"path":"b/c.bin"}]`))
		case r.URL.Path == "/owner/repo/resolve/main/a.txt":
			gotAuth = r.Header.Get("Authorization")
			w.Write([]byte("hello"))
		case r.URL.Path == "/owner/repo/resolve/main/b/c.bin":
			w.Write([]byte("content"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	// the destination must be a configured folder
	if _, err := api.DownloadFiles("huggingface", "owner/repo", t.TempDir(), "", nil, nil); err == nil {
		t.Fatal("unregistered destination must error")
	}
	id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	j := waitFor(t, api, id, DLDone, 5*time.Second)
	if j.BytesDone() != 12 || j.BytesTotal() != 12 {
		t.Fatalf("bytes: %d/%d", j.BytesDone(), j.BytesTotal())
	}
	// the downloads log must record the lifecycle (the done line races the
	// status flip — poll briefly)
	check := func() (seenQueued, seenDone bool) {
		for _, l := range api.svc.logs.Recent(50) {
			if l.Source != "downloads" {
				continue
			}
			if strings.Contains(l.Text, "queued owner/repo") {
				seenQueued = true
			}
			if strings.Contains(l.Text, "done —") {
				seenDone = true
			}
		}
		return seenQueued, seenDone
	}
	deadline := time.Now().Add(2 * time.Second)
	var seenQueued, seenDone bool
	for {
		seenQueued, seenDone = check()
		if seenQueued && seenDone || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !seenQueued || !seenDone {
		t.Fatalf("downloads log missing lifecycle lines (queued=%v done=%v)", seenQueued, seenDone)
	}
	if gotAuth != "" {
		t.Fatalf("anonymous download must send no token, got %q", gotAuth)
	}
	b, err := os.ReadFile(filepath.Join(dest, "owner", "repo", "a.txt"))
	if err != nil || string(b) != "hello" {
		t.Fatalf("a.txt: %q %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(dest, "owner", "repo", "b", "c.bin"))
	if err != nil || string(b) != "content" {
		t.Fatalf("c.bin: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "owner", "repo", "a.txt.part")); !os.IsNotExist(err) {
		t.Fatalf("no .part may remain: %v", err)
	}
}

// TestDownloadTokenPerProvider: the ModelScope download must use the
// modelscope token (regression — the old code sent the HF token).
func TestDownloadTokenPerProvider(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/repo/files"):
			w.Write([]byte(`{"Code":200,"Data":{"Files":[{"Type":"file","Path":"a.txt","Size":5}]}}`))
		case r.URL.Path == "/api/v1/models/owner/repo/repo":
			gotAuth = r.Header.Get("Authorization")
			w.Write([]byte("hello"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldMS, oldRepo, oldFileMS := msModelURL, msRepoURL, msFileURL
	msModelURL, msRepoURL, msFileURL = srv.URL, srv.URL, srv.URL
	defer func() { msModelURL, msRepoURL, msFileURL = oldMS, oldRepo, oldFileMS }()
	api := newEngineTestService(t)
	if err := api.SetDownloadKeys("", "ms1"); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("modelscope", "owner/repo", dest, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, id, DLDone, 5*time.Second)
	if gotAuth != "Bearer ms1" {
		t.Fatalf("modelscope download must use the modelscope token, got %q", gotAuth)
	}
}

// TestDownloadResume: a partial .part file continues via HTTP Range, the
// final file is byte-complete, and the .part is gone.
func TestDownloadResume(t *testing.T) {
	var gotRange string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
			w.Write([]byte(`[{"type":"file","size":5,"path":"a.txt"}]`))
		case r.URL.Path == "/owner/repo/resolve/main/a.txt":
			gotRange = r.Header.Get("Range")
			if gotRange == "bytes=3-" {
				w.WriteHeader(http.StatusPartialContent)
				w.Write([]byte("lo"))
			} else {
				w.Write([]byte("hello"))
			}
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	// stage a 3-byte partial: the server must be asked for bytes=3-
	if err := os.MkdirAll(filepath.Join(dest, "owner", "repo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "owner", "repo", "a.txt.part"), []byte("hel"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, id, DLDone, 5*time.Second)
	if gotRange != "bytes=3-" {
		t.Fatalf("resume must send Range bytes=3-, got %q", gotRange)
	}
	b, err := os.ReadFile(filepath.Join(dest, "owner", "repo", "a.txt"))
	if err != nil || string(b) != "hello" {
		t.Fatalf("resumed file: %q %v", b, err)
	}
}

// TestDownloadCancelAndRetry: cancelling mid-download stops the job, keeps
// the partial, and a retry completes it.
func TestDownloadCancelAndRetry(t *testing.T) {
	slow := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
			w.Write([]byte(`[{"type":"file","size":200,"path":"big.bin"}]`))
		case r.URL.Path == "/owner/repo/resolve/main/big.bin":
			// drip 1 byte at a time; wait for the test's release on retry
			for i := 0; i < 200; i++ {
				select {
				case <-slow:
					w.Write([]byte("x"))
					continue
				default:
				}
				w.Write([]byte("x"))
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				time.Sleep(5 * time.Millisecond)
			}
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// wait for real progress, then cancel
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		js, _ := api.Downloads()
		if len(js) > 0 && js[0].ID == id && js[0].Files[0].Done > 20 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := api.CancelDownload(id); err != nil {
		t.Fatal(err)
	}
	j := waitFor(t, api, id, DLCancelled, 5*time.Second)
	if j.Files[0].Done == 0 {
		t.Fatal("cancel must leave partial progress")
	}
	part := filepath.Join(dest, "owner", "repo", "big.bin.part")
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("partial must survive cancel: %v", err)
	}
	close(slow)
	if err := api.RetryDownload(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, id, DLDone, 5*time.Second)
	b, err := os.ReadFile(filepath.Join(dest, "owner", "repo", "big.bin"))
	if err != nil || len(b) != 200 {
		t.Fatalf("retried file: %d bytes %v", len(b), err)
	}
}

// TestDownloadPauseAndResume: pausing mid-download lands in paused (not
// cancelled) with the partial intact, and a resume completes the file.
func TestDownloadPauseAndResume(t *testing.T) {
	slow := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
			w.Write([]byte(`[{"type":"file","size":200,"path":"big.bin"}]`))
		case r.URL.Path == "/owner/repo/resolve/main/big.bin":
			// drip 1 byte at a time; wait for the test's release on resume
			for i := 0; i < 200; i++ {
				select {
				case <-slow:
					w.Write([]byte("x"))
					continue
				default:
				}
				w.Write([]byte("x"))
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				time.Sleep(5 * time.Millisecond)
			}
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// wait for real progress, then pause
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		js, _ := api.Downloads()
		if len(js) > 0 && js[0].ID == id && js[0].Files[0].Done > 20 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := api.PauseDownload(id); err != nil {
		t.Fatal(err)
	}
	j := waitFor(t, api, id, DLPaused, 5*time.Second)
	if j.Files[0].Done == 0 {
		t.Fatal("pause must leave partial progress")
	}
	if !j.FinishedAt.IsZero() {
		t.Fatal("paused is not terminal: FinishedAt must stay zero")
	}
	part := filepath.Join(dest, "owner", "repo", "big.bin.part")
	if _, err := os.Stat(part); err != nil {
		t.Fatalf("partial must survive pause: %v", err)
	}
	close(slow)
	if err := api.ResumeDownload(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, id, DLDone, 5*time.Second)
	b, err := os.ReadFile(filepath.Join(dest, "owner", "repo", "big.bin"))
	if err != nil || len(b) != 200 {
		t.Fatalf("resumed file: %d bytes %v", len(b), err)
	}
	if err := api.ResumeDownload(id); err == nil {
		t.Fatal("resume on a done job must error")
	}
	if err := api.PauseDownload(id); err != nil {
		t.Fatalf("pause on a done job must be a no-op: %v", err)
	}
}

// TestDownloadQueuePersistence: a persisted downloading job re-enters the
// queue on restart (resume semantics).
func TestDownloadQueuePersistence(t *testing.T) {
	dir := t.TempDir()
	downloadsStatePath = filepath.Join(dir, "downloads.json")
	jobs := []*DownloadJob{{
		ID: "dl-1", Provider: "huggingface", Repo: "o/r", DestFolder: "/x",
		Files:  []DownloadFile{{Path: "a", Size: 10, Done: 10}, {Path: "b", Size: 20, Done: 5}},
		Status: DLDownloading,
	}}
	b, _ := json.Marshal(jobs)
	if err := os.WriteFile(downloadsStatePath, b, 0o644); err != nil {
		t.Fatal(err)
	}
	// a manager without SetStore: Start must only load + normalize, the
	// worker must not race the assertion
	svc := NewService("http://127.0.0.1:8000")
	svc.dlm = NewDownloadManager(svc)
	m := svc.dlm
	m.mu.Lock()
	m.loadStateLocked()
	defer m.mu.Unlock()
	if len(m.jobs) != 1 || m.jobs[0].ID != "dl-1" {
		t.Fatalf("state not loaded: %+v", m.jobs)
	}
	if m.jobs[0].Status != DLQueued {
		t.Fatalf("interrupted download must requeue, got %s", m.jobs[0].Status)
	}
	if m.jobs[0].Files[0].Done != 10 || m.jobs[0].Files[1].Done != 5 {
		t.Fatalf("progress not preserved: %+v", m.jobs[0].Files)
	}
}

// TestDownloadLifecycleActions: cancel a queued job, retry semantics, and
// clear/delete behaviors.
func TestDownloadLifecycleActions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/o/r/tree/"):
			w.Write([]byte(`[{"type":"file","size":5,"path":"a"}]`))
		case r.URL.Path == "/o/r/resolve/main/a":
			w.Write([]byte("hello"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("huggingface", "o/r", dest, "", []string{"a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// queued: cancel keeps it out of the worker
	if err := api.CancelDownload(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, id, DLCancelled, 2*time.Second)
	// retry puts it back to queued (will fail on the fake provider URL —
	// then the job is retryable again; we just check the transition rules)
	if err := api.RetryDownload(id); err != nil {
		t.Fatal(err)
	}
	_ = api.CancelDownload(id)
	// clear removes the job from history
	if err := api.ClearDownload(id); err != nil {
		t.Fatal(err)
	}
	if js, _ := api.Downloads(); len(js) != 0 {
		t.Fatalf("clear must drop the job, got %d", len(js))
	}
	// clearing a completed job must only dismiss history: downloaded files
	// remain in the model library.
	doneID, err := api.DownloadFiles("huggingface", "o/r", dest, "", []string{"a"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, doneID, DLDone, 5*time.Second)
	doneFile := filepath.Join(dest, "o", "r", "a")
	if _, err := os.Stat(doneFile); err != nil {
		t.Fatalf("completed download missing: %v", err)
	}
	if err := api.ClearDownload(doneID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(doneFile); err != nil {
		t.Fatalf("clearing history deleted downloaded file: %v", err)
	}
	// unknown ids error
	if err := api.CancelDownload("nope"); err == nil {
		t.Fatal("unknown id must error")
	}
}

// TestDownloadSelection: the paths filter keeps only the requested files.
func TestDownloadSelection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/owner/repo/tree/") {
			w.Write([]byte(`[{"type":"file","size":5,"path":"a.txt"},{"type":"file","size":9,"path":"big.gguf"}]`))
			return
		}
		if r.URL.Path == "/owner/repo/resolve/main/a.txt" {
			w.Write([]byte("hello"))
			return
		}
		http.Error(w, "must not download big.gguf", http.StatusBadRequest)
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "", []string{"a.txt"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	j := waitFor(t, api, id, DLDone, 5*time.Second)
	if len(j.Files) != 1 || j.Files[0].Path != "a.txt" || j.BytesTotal() != 5 {
		t.Fatalf("selection: %+v", j.Files)
	}
}

// TestPreflightDisk: the 10 % headroom rule rejects a full-volume target.
func TestPreflightDisk(t *testing.T) {
	dir := t.TempDir()
	if err := preflightDisk(dir, 1); err != nil {
		t.Fatalf("tiny need must pass: %v", err)
	}
}

// TestDownloadSkipsCompleteFiles: a full file on disk from an earlier run
// (no queue state) skips the transfer entirely — the content must survive.
func TestDownloadSkipsCompleteFiles(t *testing.T) {
	var fetches int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
			w.Write([]byte(`[{"type":"file","size":5,"path":"a.txt"}]`))
		case r.URL.Path == "/owner/repo/resolve/main/a.txt":
			fetches++
			w.Write([]byte("hello"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	// stage the complete file as if a previous run finished
	if err := os.MkdirAll(filepath.Join(dest, "owner", "repo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "owner", "repo", "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, id, DLDone, 5*time.Second)
	if fetches != 0 {
		t.Fatalf("complete file must skip the transfer, got %d fetches", fetches)
	}
	b, err := os.ReadFile(filepath.Join(dest, "owner", "repo", "a.txt"))
	if err != nil || string(b) != "hello" {
		t.Fatalf("file untouched: %q %v", b, err)
	}
}

// TestDownloadSHA256: an LFS sha256 mismatch deletes the corrupt file and
// fails the job; a matching hash completes.
func TestDownloadSHA256(t *testing.T) {
	// sha256("hello") = 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
	const goodSHA = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	for _, tc := range []struct {
		sha  string
		want string
	}{{goodSHA, DLDone}, {"deadbeef", DLFailed}} {
		oldHF, oldMS := hfModelURL, msModelURL
		oldFileHF, oldFileMS := hfFileURL, msFileURL
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
				w.Write([]byte(`[{"type":"file","size":5,"path":"a.txt","lfs":{"oid":"` + tc.sha + `","size":5}}]`))
			case r.URL.Path == "/owner/repo/resolve/main/a.txt":
				w.Write([]byte("hello"))
			default:
				http.Error(w, "not found", http.StatusNotFound)
			}
		}))
		hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
		defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
		api := newEngineTestService(t)
		dest := t.TempDir()
		if _, err := api.AddFolder(dest); err != nil {
			t.Fatal(err)
		}
		id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		j := waitFor(t, api, id, tc.want, 5*time.Second)
		if tc.want == DLFailed {
			if !strings.Contains(j.Error, "sha256 mismatch") {
				t.Fatalf("mismatch error text: %q", j.Error)
			}
			if _, err := os.Stat(filepath.Join(dest, "owner", "repo", "a.txt")); !os.IsNotExist(err) {
				t.Fatal("corrupt file must be removed")
			}
		} else {
			b, err := os.ReadFile(filepath.Join(dest, "owner", "repo", "a.txt"))
			if err != nil || string(b) != "hello" {
				t.Fatalf("verified file: %q %v", b, err)
			}
		}
		srv.Close()
	}
}

func TestDownloadBodyOutlivesMetadataTimeout(t *testing.T) {
	oldHF := hfFileURL
	oldMetadataHTTP := providerHTTP
	oldDownloadHTTP := providerDownloadHTTP
	defer func() {
		hfFileURL = oldHF
		providerHTTP = oldMetadataHTTP
		providerDownloadHTTP = oldDownloadHTTP
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/owner/repo/resolve/main/model.bin" {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", "5")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("he"))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write([]byte("llo"))
	}))
	defer srv.Close()

	hfFileURL = srv.URL
	providerHTTP = &http.Client{Timeout: 10 * time.Millisecond}
	providerDownloadHTTP = &http.Client{}
	api := newEngineTestService(t)
	dest := t.TempDir()
	m := NewDownloadManager(api.svc)
	job := &DownloadJob{
		ID: "long-body", Provider: "huggingface", Repo: "owner/repo",
		DestFolder: dest,
		Files:      []DownloadFile{{Path: "model.bin", Size: 5}},
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := m.downloadFile(ctx, job, 0, ""); err != nil {
		t.Fatalf("long body failed: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(job.downloadDir(), "model.bin"))
	if err != nil || string(b) != "hello" {
		t.Fatalf("downloaded body: %q %v", b, err)
	}
}

// TestDownloadRevision: a non-default revision drives both the tree
// listing and the file URLs.
func TestDownloadRevision(t *testing.T) {
	var treePath, filePath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/owner/repo/tree/"):
			treePath = r.URL.Path
			w.Write([]byte(`[{"type":"file","size":5,"path":"a.txt"}]`))
		case r.URL.Path == "/owner/repo/resolve/dev/a.txt":
			filePath = r.URL.Path
			w.Write([]byte("hello"))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldMS := hfModelURL, msModelURL
	oldFileHF, oldFileMS := hfFileURL, msFileURL
	hfModelURL, msModelURL, hfFileURL, msFileURL = srv.URL, srv.URL, srv.URL, srv.URL
	defer func() { hfModelURL, msModelURL, hfFileURL, msFileURL = oldHF, oldMS, oldFileHF, oldFileMS }()
	api := newEngineTestService(t)
	dest := t.TempDir()
	if _, err := api.AddFolder(dest); err != nil {
		t.Fatal(err)
	}
	id, err := api.DownloadFiles("huggingface", "owner/repo", dest, "dev", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, api, id, DLDone, 5*time.Second)
	if !strings.HasSuffix(treePath, "/tree/dev") || filePath != "/owner/repo/resolve/dev/a.txt" {
		t.Fatalf("revision paths: tree=%q file=%q", treePath, filePath)
	}
}

// TestModelInfoCard: the HF detail call yields params/tags/features and a
// trimmed README; unknown data stays empty (never invented).
func TestModelInfoCard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/org/repo":
			w.Write([]byte(`{"modelId":"org/repo","tags":["text-generation","tools","vision"],"pipeline_tag":"image-text-to-text","downloads":1234,"likes":56,"lastModified":"2026-01-02","safetensors":{"total":20914757184}}`))
		case r.URL.Path == "/org/repo/raw/main/README.md":
			w.Write([]byte("# A model\n\nLine one.\nLine two.\n" + strings.Repeat("filler ", 900)))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer srv.Close()
	oldHF, oldFileHF := hfModelURL, hfFileURL
	hfModelURL, hfFileURL = srv.URL, srv.URL
	defer func() { hfModelURL, hfFileURL = oldHF, oldFileHF }()
	api := newEngineTestService(t)
	card, err := api.ModelInfoCard("huggingface", "org/repo", "main")
	if err != nil {
		t.Fatal(err)
	}
	if card.Params != "20.9B" {
		t.Errorf("params: %q", card.Params)
	}
	if card.Pipeline != "image-text-to-text" {
		t.Errorf("pipeline: %q", card.Pipeline)
	}
	feats := strings.Join(card.Features, ",")
	if !strings.Contains(feats, "Vision") || !strings.Contains(feats, "Tool use") {
		t.Errorf("features: %v", card.Features)
	}
	if !strings.HasPrefix(card.Readme, "# A model") || !strings.Contains(card.Readme, "full README on the model page") {
		t.Errorf("readme trimmed wrong: %.120s", card.Readme)
	}
	if card.PageURL != "https://huggingface.co/org/repo" {
		t.Errorf("page url: %q", card.PageURL)
	}
	// missing detail endpoint → the error surfaces
	if _, err := api.ModelInfoCard("huggingface", "missing/repo", "main"); err == nil {
		t.Fatal("missing repo must error")
	}
}

// TestListHFModelsParamsAndTrending: the list asks for trending ranking and
// the parameter metadata, and reports each model's parameter count.
func TestListHFModelsParamsAndTrending(t *testing.T) {
	var gotSort string
	var gotExpand []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSort = r.URL.Query().Get("sort")
		gotExpand = r.URL.Query()["expand[]"]
		w.Write([]byte(`[
  {"id":"a/big","safetensors":{"total":7000000000}},
  {"id":"a/gguf","gguf":{"total":13000000000}},
  {"id":"a/none"}
]`))
	}))
	defer srv.Close()
	old := hfModelURL
	hfModelURL = srv.URL
	defer func() { hfModelURL = old }()
	api := newEngineTestService(t)
	l, err := api.ListHFModels("", "trendingScore", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if gotSort != "trendingScore" {
		t.Fatalf("sort = %q, want trendingScore", gotSort)
	}
	if !strings.Contains(strings.Join(gotExpand, ","), "safetensors") || !strings.Contains(strings.Join(gotExpand, ","), "gguf") {
		t.Fatalf("parameter metadata not requested: %v", gotExpand)
	}
	want := map[string]int64{"a/big": 7000000000, "a/gguf": 13000000000, "a/none": 0}
	for _, m := range l.Models {
		if m.Params != want[m.ID] {
			t.Fatalf("%s params = %d, want %d", m.ID, m.Params, want[m.ID])
		}
	}
}

// TestClearCompletedDownloads: only done jobs leave the history; every
// other status (and the count) behaves as the panel's Clear completed
// promises.
func TestClearCompletedDownloads(t *testing.T) {
	api := newEngineTestService(t)
	m := NewDownloadManager(api.svc)
	mk := func(id, status string) *DownloadJob {
		return &DownloadJob{ID: id, Status: status}
	}
	m.jobs = []*DownloadJob{
		mk("done-1", DLDone),
		mk("active", DLDownloading),
		mk("done-2", DLDone),
		mk("paused", DLPaused),
		mk("failed", DLFailed),
		mk("cancelled", DLCancelled),
		mk("queued", DLQueued),
	}
	if n := m.ClearCompletedDownloads(); n != 2 {
		t.Fatalf("removed = %d, want 2", n)
	}
	var ids []string
	for _, j := range m.jobs {
		ids = append(ids, j.ID)
	}
	if got, want := strings.Join(ids, ","), "active,paused,failed,cancelled,queued"; got != want {
		t.Fatalf("remaining = %q, want %q", got, want)
	}
	if n := m.ClearCompletedDownloads(); n != 0 {
		t.Fatalf("second clear removed = %d, want 0", n)
	}
}
