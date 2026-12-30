package splash

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"splashmanager/store"
)

// ModelEntry is one model from a download provider's list (HuggingFace or
// ModelScope); the Download view renders it.
type ModelEntry struct {
	ID        string   `json:"id"`
	Sub       string   `json:"sub"`
	Size      int64    `json:"size"`
	Downloads int64    `json:"downloads"`
	Params    int64    `json:"params"` // parameter count; 0 when the provider does not report it
	Tags      []string `json:"tags"`
	Library   string   `json:"library"`
	Format    string   `json:"format"` // gguf | mlx | "" (unknown)
}

// formatOf derives the serving format from the provider's libraries/tags.
func formatOf(library string, tags []string) string {
	has := func(sub string) bool {
		if strings.Contains(strings.ToLower(library), sub) {
			return true
		}
		for _, t := range tags {
			if strings.Contains(strings.ToLower(t), sub) {
				return true
			}
		}
		return false
	}
	if has("gguf") {
		return "gguf"
	}
	if has("mlx") {
		return "mlx"
	}
	return ""
}

// ProviderList is one page of a provider's model list. Next carries the
// HuggingFace cursor for the following page ("" when done); Total is the
// ModelScope result count (0 when the provider does not report it).
type ProviderList struct {
	Models []ModelEntry `json:"models"`
	Next   string       `json:"next"`
	Total  int64        `json:"total"`
}

// DownloadKeys are the provider tokens (empty = unset). Public models list
// without a token; a token adds private repos and higher rate limits.
type DownloadKeys struct {
	HF         string `json:"hf"`
	ModelScope string `json:"modelscope"`
}

// providerLog receives every provider HTTP call for the Logs view
// ("downloads" filter): method, URL and outcome — the way to see exactly
// which request failed. Wired to the service's log buffer at startup.
var providerLog = func(format string, a ...any) {}

var (
	// test-overridable, as githubLatestURL
	hfModelURL = "https://huggingface.co/api/models"
	msModelURL = "https://modelscope.cn/openapi/v1/models"
	// repo files live under api/v1 (openapi/v1 only serves search)
	msRepoURL   = "https://modelscope.cn/api/v1/models"
	msSearchURL = "https://modelscope.cn/api/v1/dolphin/models"
	hfFileURL   = "https://huggingface.co"
	msFileURL   = "https://modelscope.cn"
)

const providerLimit = 50

var providerHTTP = &http.Client{Timeout: 20 * time.Second}

// File downloads may run for minutes or hours. Client.Timeout is a total
// request budget (headers + body), so it must not apply to large model files.
// Only the wait for response headers is bounded; cancellation remains handled
// by the job context.
var providerDownloadHTTP = func() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: tr}
}()

// providerGet fetches a provider endpoint with an optional Bearer token and
// unmarshals the 200 body into out.
func providerGet(ctx context.Context, rawURL, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := providerHTTP.Do(req)
	if err != nil {
		providerLog("GET %s → error: %v", rawURL, err)
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	providerLog("GET %s → %d", rawURL, resp.StatusCode)
	if resp.StatusCode != http.StatusOK {
		msg := strings.ToValidUTF8(string(body), "?")
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return fmt.Errorf("provider: HTTP %d %s", resp.StatusCode, msg)
	}
	return json.Unmarshal(body, out)
}

// downloadKeys reads the stored provider tokens ("" when unset).
func (a API) downloadKeys() DownloadKeys {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return DownloadKeys{}
	}
	hf, _ := st.GetSetting("hf_token")
	ms, _ := st.GetSetting("modelscope_token")
	return DownloadKeys{HF: hf, ModelScope: ms}
}

// DownloadKeys returns the stored provider tokens (empty when unset).
func (a API) DownloadKeys() (DownloadKeys, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return DownloadKeys{}, fmt.Errorf("store not ready")
	}
	return a.downloadKeys(), nil
}

// SetDownloadKeys persists the provider tokens (empty clears one).
func (a API) SetDownloadKeys(hf, modelscope string) error {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return fmt.Errorf("store not ready")
	}
	if err := st.SetSetting("hf_token", hf); err != nil {
		return err
	}
	return st.SetSetting("modelscope_token", modelscope)
}

// providerGetRaw fetches a provider endpoint with an optional Bearer token
// and returns the raw body plus response headers (HuggingFace pagination
// rides the Link header).
func providerGetRaw(ctx context.Context, rawURL, token string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := providerHTTP.Do(req)
	if err != nil {
		providerLog("GET %s → error: %v", rawURL, err)
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, nil, err
	}
	providerLog("GET %s → %d", rawURL, resp.StatusCode)
	if resp.StatusCode != http.StatusOK {
		msg := strings.ToValidUTF8(string(body), "?")
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return nil, nil, fmt.Errorf("provider: HTTP %d %s", resp.StatusCode, msg)
	}
	return body, resp.Header, nil
}

// providerPostRaw fetches a provider endpoint with a JSON PUT body (the
// ModelScope search API is PUT-based) and returns the raw body.
func providerPutRaw(ctx context.Context, rawURL, token string, payload any) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, rawURL, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := providerHTTP.Do(req)
	if err != nil {
		providerLog("PUT %s → error: %v", rawURL, err)
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	providerLog("PUT %s → %d", rawURL, resp.StatusCode)
	if resp.StatusCode != http.StatusOK {
		msg := strings.ToValidUTF8(string(body), "?")
		if len(msg) > 200 {
			msg = msg[:200] + "…"
		}
		return nil, fmt.Errorf("provider: HTTP %d %s", resp.StatusCode, msg)
	}
	return body, nil
}

// hfSort validates the HuggingFace sort key (downloads, likes,
// lastModified) — anything else falls back to downloads.
func hfSort(sort string) string {
	switch sort {
	case "likes", "lastModified", "trendingScore":
		return sort
	default:
		return "downloads"
	}
}

// ListHFModels returns one page of HuggingFace models (50 rows), searched
// by name, optionally filtered to a format tag (gguf/mlx, the way the
// HF website does), sorted by downloads / likes / lastModified. Next-page
// pagination rides the Link header cursor; empty search = the global list.
func (a API) ListHFModels(search string, sort string, filter string, cursor string) (ProviderList, error) {
	var raw []struct {
		ID          string   `json:"id"`
		Pipeline    string   `json:"pipeline_tag"`
		Library     string   `json:"library_name"`
		Downloads   int64    `json:"downloads"`
		Likes       int64    `json:"likes"`
		Tags        []string `json:"tags"`
		Safetensors *struct {
			Total float64 `json:"total"`
		} `json:"safetensors"`
		GGUF *struct {
			Total float64 `json:"total"`
		} `json:"gguf"`
	}
	q := url.Values{}
	q.Set("limit", strconv.Itoa(providerLimit))
	q.Set("sort", hfSort(sort))
	q.Set("direction", "-1")
	// the chips filter server-side: HF's filter= tag matches gguf/mlx
	// exactly the way the website does it (library= is unreliable — it
	// matches non-mlx libraries too)
	if filter == "gguf" || filter == "mlx" {
		q.Set("filter", filter)
	}
	for _, exp := range []string{"downloads", "likes", "library_name", "pipeline_tag", "tags", "safetensors", "gguf"} {
		q.Add("expand[]", exp)
	}
	if search != "" {
		q.Set("search", search)
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	body, header, err := providerGetRaw(context.Background(), hfModelURL+"?"+q.Encode(), a.downloadKeys().HF)
	if err != nil {
		return ProviderList{}, err
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return ProviderList{}, err
	}
	out := make([]ModelEntry, 0, len(raw))
	for _, m := range raw {
		sub := m.Pipeline
		if sub == "" {
			sub = m.Library
		}
		if lic := licenseOf(m.Tags); lic != "" {
			if sub != "" {
				sub += " · "
			}
			sub += lic
		}
		var params int64
		switch {
		case m.Safetensors != nil && m.Safetensors.Total > 0:
			params = int64(m.Safetensors.Total)
		case m.GGUF != nil && m.GGUF.Total > 0:
			params = int64(m.GGUF.Total)
		}
		out = append(out, ModelEntry{
			ID: m.ID, Sub: sub, Downloads: m.Downloads,
			Tags: m.Tags, Library: m.Library,
			Format: formatOf(m.Library, m.Tags), Params: params,
		})
	}
	return ProviderList{Models: out, Next: nextCursor(header.Get("Link"))}, nil
}

// licenseOf pulls the "license:…" tag out of a tag list.
func licenseOf(tags []string) string {
	for _, t := range tags {
		if strings.HasPrefix(t, "license:") {
			return strings.TrimPrefix(t, "license:")
		}
	}
	return ""
}

// nextCursor extracts the rel="next" URL's cursor value from a Link
// header; "" when there is no next page.
func nextCursor(link string) string {
	if link == "" {
		return ""
	}
	for _, part := range strings.Split(link, ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, `rel="next"`) {
			continue
		}
		u, err := url.Parse(strings.Trim(strings.Split(part, ";")[0], "<> "))
		if err != nil {
			return ""
		}
		return u.Query().Get("cursor")
	}
	return ""
}

// ListModelScopeModels returns one page of ModelScope models (50 rows),
// searched by name and page-numbered — the dolphin search API supports
// both (the plain openapi list does not).
func (a API) ListModelScopeModels(search string, sort string, filter string, page int) (ProviderList, error) {
	if page < 1 {
		page = 1
	}
	payload := map[string]any{
		"PageSize":   providerLimit,
		"PageNumber": page,
		"SortBy":     "Default",
	}
	if search != "" {
		payload["Name"] = search
	}
	body, err := providerPutRaw(context.Background(), msSearchURL, a.downloadKeys().ModelScope, payload)
	if err != nil {
		return ProviderList{}, err
	}
	var raw struct {
		Code int `json:"Code"`
		Data struct {
			Model struct {
				Models []struct {
					Path      string `json:"Path"`
					Name      string `json:"Name"`
					Downloads int64  `json:"Downloads"`
					Tasks     []struct {
						Name string `json:"Name"`
					} `json:"Tasks"`
					Tags        []string `json:"Tags"`
					Libraries   []string `json:"Libraries"`
					StorageSize int64    `json:"StorageSize"`
					License     string   `json:"License"`
				} `json:"Models"`
				TotalCount int64 `json:"TotalCount"`
			} `json:"Model"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return ProviderList{}, err
	}
	if raw.Code != 200 {
		return ProviderList{}, fmt.Errorf("modelscope: request failed with code %d", raw.Code)
	}
	out := make([]ModelEntry, 0, len(raw.Data.Model.Models))
	for _, m := range raw.Data.Model.Models {
		if filter != "" && formatOf(strings.Join(m.Libraries, ","), m.Tags) != filter {
			continue
		}
		var tasks []string
		for _, t := range m.Tasks {
			if t.Name != "" {
				tasks = append(tasks, t.Name)
			}
		}
		out = append(out, ModelEntry{
			ID:        strings.TrimSuffix(m.Path+"/"+m.Name, "/"),
			Sub:       strings.Join(tasks, ", "),
			Downloads: m.Downloads,
		})
	}
	return ProviderList{Models: out, Total: raw.Data.Model.TotalCount}, nil
}

// ProviderFile is one file inside a provider model repo.
type ProviderFile struct {
	Path   string `json:"Path"`
	Size   int64  `json:"Size"`
	SHA256 string `json:"sha256,omitempty"` // LFS oid (HuggingFace); "" = size check only
}

// ListProviderFiles returns the files of one provider model repo (only
// files; directories are skipped) at the requested revision.
func (a API) ListProviderFiles(provider string, repo string, revision string) ([]ProviderFile, error) {
	keys := a.downloadKeys()
	tok := keys.HF
	return listProviderFiles(provider, repo, revision, tok)
}

// ModelInfoCard is the download page's model summary: what the provider
// pages show next to the download button.
type ModelInfoCard struct {
	Provider     string   `json:"provider"`
	Repo         string   `json:"repo"`
	Params       string   `json:"params"` // "20.9B", "" when the provider does not report it
	Pipeline     string   `json:"pipeline"`
	Tags         []string `json:"tags"`
	Features     []string `json:"features"` // Tool use / Vision / Video / Speech…
	Downloads    int64    `json:"downloads"`
	Likes        int64    `json:"likes"`
	LastModified string   `json:"last_modified"`
	Readme       string   `json:"readme"` // plain text, trimmed
	PageURL      string   `json:"page_url"`
}

// featureBadges maps a provider's pipeline/tags onto the feature badges
// the download pages list. Only features the provider actually reports.
func featureBadges(pipeline string, tags []string) []string {
	has := func(sub string) bool {
		for _, t := range tags {
			if strings.Contains(strings.ToLower(t), sub) {
				return true
			}
		}
		return false
	}
	var out []string
	add := func(f string) {
		for _, o := range out {
			if o == f {
				return
			}
		}
		out = append(out, f)
	}
	switch pipeline {
	case "text-generation", "text2text-generation":
		add("Text generation")
	case "image-text-to-text", "image-to-image", "any-to-any":
		add("Vision")
		if pipeline == "image-text-to-text" {
			add("Text generation")
		}
	case "video-to-video", "image-to-video":
		add("Video")
	case "text-to-speech", "text-to-audio":
		add("Speech")
	case "text-ranking":
		add("Reranking")
	case "text-embedding", "feature-extraction":
		add("Embeddings")
	}
	if has("tools") || has("tool-use") || has("tool_use") {
		add("Tool use")
	}
	if has("vision") || has("multimodal") {
		add("Vision")
	}
	if has("video") {
		add("Video")
	}
	return out
}

// humanParams formats a parameter count the way the download pages do
// (2B, 20.9B, 1.2T).
func humanParams(n float64) string {
	switch {
	case n >= 1e12:
		return fmt.Sprintf("%.1fT", n/1e12)
	case n >= 1e9:
		if n >= 1e10 {
			return fmt.Sprintf("%.1fB", n/1e9)
		}
		return fmt.Sprintf("%.1fB", n/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%dM", int(n/1e6))
	default:
		return ""
	}
}

// trimReadme keeps the plain-text README readable without rendering markdown.
func trimReadme(text string, max int) string {
	text = strings.ToValidUTF8(text, "")
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if len(text) > max {
		if i := strings.LastIndex(text[:max], "\n"); i > max/2 {
			max = i
		}
		text = text[:max] + "\n\n… (full README on the model page)"
	}
	return text
}

// ModelInfoCard fetches a provider model's page summary. HuggingFace: one
// detail call + the raw README. ModelScope: best-effort — its detail
// fields vary, so absent data stays empty (never invented).
func (a API) ModelInfoCard(provider string, repo string, revision string) (ModelInfoCard, error) {
	keys := a.downloadKeys()
	out := ModelInfoCard{Provider: provider, Repo: repo}
	ctx := context.Background()
	rev := revision
	if rev == "" {
		rev = "main"
		if provider == "modelscope" {
			rev = "master"
		}
	}
	switch provider {
	case "huggingface":
		var raw struct {
			ModelID      string   `json:"modelId"`
			Tags         []string `json:"tags"`
			Pipeline     string   `json:"pipeline_tag"`
			Downloads    int64    `json:"downloads"`
			Likes        int64    `json:"likes"`
			LastModified string   `json:"lastModified"`
			Safetensors  *struct {
				Total float64 `json:"total"`
			} `json:"safetensors"`
			GGUF *struct {
				Total float64 `json:"total"`
			} `json:"gguf"`
		}
		if err := providerGet(ctx, fmt.Sprintf("%s/%s", hfModelURL, repo), keys.HF, &raw); err != nil {
			return out, err
		}
		out.Pipeline = raw.Pipeline
		out.Tags = raw.Tags
		out.Features = featureBadges(raw.Pipeline, raw.Tags)
		out.Downloads, out.Likes, out.LastModified = raw.Downloads, raw.Likes, raw.LastModified
		switch {
		case raw.Safetensors != nil && raw.Safetensors.Total > 0:
			out.Params = humanParams(raw.Safetensors.Total)
		case raw.GGUF != nil && raw.GGUF.Total > 0:
			out.Params = humanParams(raw.GGUF.Total)
		}
		out.PageURL = "https://huggingface.co/" + repo
		body, header, err := providerGetRaw(ctx, fmt.Sprintf("%s/%s/raw/%s/README.md", hfFileURL, repo, url.PathEscape(rev)), keys.HF)
		if err == nil {
			out.Readme = trimReadme(string(body), 4000)
		}
		_ = header
		return out, nil
	case "modelscope":
		out.PageURL = "https://modelscope.cn/models/" + repo
		var raw struct {
			Code int            `json:"Code"`
			Data map[string]any `json:"Data"`
		}
		if err := providerGet(ctx, fmt.Sprintf("%s/api/v1/models/%s", msFileURL, repo), keys.ModelScope, &raw); err != nil {
			return out, err
		}
		if raw.Code == 200 && raw.Data != nil {
			if tags, ok := raw.Data["Tags"].([]any); ok {
				for _, t := range tags {
					if ts, ok := t.(string); ok && ts != "" {
						out.Tags = append(out.Tags, ts)
					}
				}
				out.Features = featureBadges("", out.Tags)
			}
			if dl, ok := raw.Data["Downloads"].(float64); ok {
				out.Downloads = int64(dl)
			}
			if p, ok := raw.Data["Params"].(float64); ok && p > 0 {
				out.Params = humanParams(p)
			}
		}
		body, header, err := providerGetRaw(ctx, fmt.Sprintf("%s/api/v1/models/%s/repo?Revision=%s&FilePath=README.md", msFileURL, repo, url.QueryEscape(rev)), keys.ModelScope)
		if err == nil {
			out.Readme = trimReadme(string(body), 4000)
		}
		_ = header
		return out, nil
	default:
		return out, fmt.Errorf("unknown provider: %s", provider)
	}
}

// DownloadFiles enqueues a background download of the selected repo files
// (empty selection = every file) into a configured library folder. Returns
// the job id; progress rides API.Downloads.
func (a API) DownloadFiles(provider, repo, destFolder, revision string, paths, removePaths []string) (string, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return "", fmt.Errorf("store not ready")
	}
	known := false
	if fs, err := st.Folders(); err == nil {
		for _, f := range fs {
			if f.Path == destFolder {
				known = true
				break
			}
		}
	}
	if !known {
		return "", fmt.Errorf("destination is not a configured model folder")
	}
	if a.svc.dlm == nil {
		return "", fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.Enqueue(provider, repo, destFolder, revision, paths, removePaths)
}

// ModelUpdate describes a provider-backed model update.
type ModelUpdate struct {
	ID              string `json:"id"`
	Provider        string `json:"provider"`
	Repo            string `json:"repo"`
	Revision        string `json:"revision"`
	CurrentRevision string `json:"current_revision"`
	Available       bool   `json:"available"`
	Error           string `json:"error,omitempty"`
}

// providerRepo resolves the remote repo an update check should query
// for a local model: its registry ID when that is already org/repo (HF
// hub cache scans), else the <folder>/<org>/<repo> layout app downloads
// and plain clones use, which the scan IDs by bare folder name. Loose
// models at a folder root have no derivable repo and are skipped.
func providerRepo(m store.Model, folders []store.Folder) (string, bool) {
	if strings.Contains(m.ID, "/") {
		return m.ID, true
	}
	for _, f := range folders {
		rel, err := filepath.Rel(f.Path, m.Path)
		if err != nil {
			continue
		}
		org, name, ok := strings.Cut(rel, string(filepath.Separator))
		if !ok || org == "" || org == ".." || name == "" || strings.Contains(name, string(filepath.Separator)) {
			continue
		}
		return org + "/" + name, true
	}
	return "", false
}

// remoteRevision resolves a repo's current remote revision: the HF
// commit sha (lastModified fallback), or the pseudo-revision "main"
// for ModelScope, whose check has no sha to compare against.
func remoteRevision(ctx context.Context, provider, repo, hfToken string) (string, error) {
	if provider == "modelscope" {
		return "main", nil
	}
	body, _, err := providerGetRaw(ctx, hfModelURL+"/"+repo, hfToken)
	if err != nil {
		return "", err
	}
	var meta struct {
		Sha          string `json:"sha"`
		LastModified string `json:"lastModified"`
	}
	if json.Unmarshal(body, &meta) == nil && meta.Sha != "" {
		return meta.Sha, nil
	}
	if meta.LastModified != "" {
		return meta.LastModified, nil
	}
	return "", fmt.Errorf("remote revision unavailable")
}

// CheckModelUpdates compares provider remote revisions with local revision
// metadata. Models without a resolvable provider repo are skipped.
func (a API) CheckModelUpdates() ([]ModelUpdate, error) {
	a.svc.mu.RLock()
	st := a.svc.st
	a.svc.mu.RUnlock()
	if st == nil {
		return nil, fmt.Errorf("store not ready")
	}
	ms, err := st.Models()
	if err != nil {
		return nil, err
	}
	folders, _ := st.Folders() // path-derived repos below; slash IDs work without it
	activeDirs := map[string]bool{}
	if a.svc.dlm != nil {
		for _, j := range a.svc.dlm.Snapshot() {
			if j.Status == DLQueued || j.Status == DLDownloading || j.Status == DLPaused {
				activeDirs[j.downloadDir()] = true
			}
		}
	}
	out := []ModelUpdate{}
	for _, m := range ms {
		repo, ok := providerRepo(m, folders)
		if !ok {
			continue
		}
		provider := "huggingface"
		if m.Provider == "modelscope" {
			provider = "modelscope"
		}
		if activeDirs[m.Path] {
			// a download is writing this folder right now: leave its
			// recorded availability untouched (resolving or comparing
			// mid-write could stamp a half-updated revision)
			out = append(out, ModelUpdate{ID: m.ID, Provider: provider, Repo: repo, CurrentRevision: m.Revision, Revision: m.Revision, Available: m.UpdateAvailable})
			continue
		}
		entry := ModelUpdate{ID: m.ID, Provider: provider, Repo: repo, CurrentRevision: m.Revision}
		if provider == "modelscope" {
			// no branch sha to compare: the manifest digest is the
			// revision (stamped at download completion)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			entries, lerr := listMSFiles(ctx, repo, "master", a.downloadKeys().ModelScope)
			cancel()
			if lerr != nil {
				entry.Error = lerr.Error()
				out = append(out, entry)
				continue
			}
			entry.Revision = manifestDigest(entries)
			entry.Available = m.Revision != entry.Revision
			_ = st.SetModelUpdate(m.ID, entry.Available)
			out = append(out, entry)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		rev, err := remoteRevision(ctx, provider, repo, a.downloadKeys().HF)
		if err != nil {
			cancel()
			entry.Error = err.Error()
			out = append(out, entry)
			continue
		}
		entry.Revision = rev
		current := m.Revision
		if current == "" && provider == "huggingface" {
			// plain-layout downloads recorded no revision: prove the
			// folder against HEAD the same way the update modal does,
			// and stamp the match so later checks agree without
			// resolving again
			if resolved, rerr := resolveLocalRevision(ctx, repo, m.Path, a.downloadKeys().HF); rerr == nil && resolved != "" {
				current = resolved
				entry.CurrentRevision = resolved
				_ = st.SetModelRevisionProvider(m.ID, provider, resolved)
			}
		}
		cancel()
		entry.Available = current == "" || current != entry.Revision
		_ = st.SetModelUpdate(m.ID, entry.Available)
		out = append(out, entry)
	}
	return out, nil
}

// ModelDownloadInfo identifies what a local model folder actually is:
// its provider repo, the revision OID that was downloaded (recorded, or
// resolved live against the provider HEAD when the folder matches it),
// the revision's publication date, and the local download date (the
// newest file mtime in the folder).
type ModelDownloadInfo struct {
	Provider       string `json:"provider"`
	Repo           string `json:"repo"`
	Revision       string `json:"revision,omitempty"`
	RevisionDateMS int64  `json:"revision_date_ms,omitempty"`
	DownloadedMS   int64  `json:"downloaded_ms,omitempty"`
}

// modelAndRepo loads a registry model by ID and resolves its provider
// repo ("" when not derivable, e.g. loose folder-root models).
func (a API) modelAndRepo(modelID string) (store.Model, string, string, error) {
	st, err := a.store()
	if err != nil {
		return store.Model{}, "", "", err
	}
	ms, err := st.Models()
	if err != nil {
		return store.Model{}, "", "", err
	}
	for _, m := range ms {
		if m.ID == modelID {
			provider := "huggingface"
			if m.Provider == "modelscope" {
				provider = "modelscope"
			}
			folders, _ := st.Folders()
			repo, _ := providerRepo(m, folders)
			return m, provider, repo, nil
		}
	}
	return store.Model{}, "", "", fmt.Errorf("no such model: %s", modelID)
}

// ModelDownloadInfo resolves the download provenance shown in the model
// settings modal. Network calls are best-effort: whatever cannot be
// resolved stays empty and the UI shows what it has.
func (a API) ModelDownloadInfo(modelID string) (ModelDownloadInfo, error) {
	var info ModelDownloadInfo
	m, provider, repo, err := a.modelAndRepo(modelID)
	if err != nil {
		return info, err
	}
	info.DownloadedMS = newestFileMtime(m.Path)
	if repo == "" {
		return info, nil
	}
	info.Provider = provider
	info.Repo = repo
	info.Revision = m.Revision
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	token := a.downloadKeys().HF
	if info.Revision == "" && provider == "huggingface" {
		if rev, rerr := resolveLocalRevision(ctx, repo, m.Path, token); rerr == nil {
			info.Revision = rev
		}
	}
	if info.Revision != "" && provider == "huggingface" {
		if revMS, rerr := hfCommitDateMS(ctx, repo, info.Revision, token); rerr == nil {
			info.RevisionDateMS = revMS
		}
	}
	if provider == "modelscope" {
		if m.Manifest != "" {
			if entries, perr := parseMSManifest(m.Manifest); perr == nil {
				info.Revision = manifestDigest(entries)
				var maxC int64
				for _, e := range entries {
					if e.Committed > maxC {
						maxC = e.Committed
					}
				}
				if maxC > 0 {
					info.RevisionDateMS = maxC * 1000
				}
			}
		} else if info.Revision == "master" || info.Revision == "main" {
			info.Revision = ""
		}
		if info.RevisionDateMS == 0 {
			var raw struct {
				Code int `json:"Code"`
				Data struct {
					LastUpdatedTime int64 `json:"LastUpdatedTime"`
				} `json:"Data"`
			}
			if err := providerGet(ctx, fmt.Sprintf("%s/api/v1/models/%s", msFileURL, repo), a.downloadKeys().ModelScope, &raw); err == nil && raw.Code == 200 && raw.Data.LastUpdatedTime > 0 {
				info.RevisionDateMS = raw.Data.LastUpdatedTime * 1000
			}
		}
	}
	return info, nil
}

// newestFileMtime is the newest modification time among the files under
// root (symlinks followed — HF hub snapshots symlink into blobs, whose
// mtime is the download time). 0 when nothing is readable.
func newestFileMtime(root string) int64 {
	var newest int64
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && (d.Name() == ".git" || d.Name() == ".cache") {
				return filepath.SkipDir
			}
			return nil
		}
		if fi, err := os.Stat(p); err == nil {
			if ms := fi.ModTime().UnixMilli(); ms > newest {
				newest = ms
			}
		}
		return nil
	})
	return newest
}

// resolveLocalRevision identifies a plain-layout model folder's remote
// revision: the provider HEAD sha when the local file set matches
// HEAD's tree exactly (names, sizes, and the git blob id of
// config.json when the repo has one), "" otherwise.
func resolveLocalRevision(ctx context.Context, repo, dir, token string) (string, error) {
	head, err := remoteRevision(ctx, "huggingface", repo, token)
	if err != nil {
		return "", err
	}
	raw, err := hfTree(ctx, repo, head, token)
	if err != nil {
		return "", err
	}
	remote := map[string]int64{}
	var configOID string
	for _, f := range raw {
		if f.Type != "file" {
			continue
		}
		remote[f.Path] = f.fileSize()
		if f.Path == "config.json" {
			configOID = f.OID
		}
	}
	local := map[string]int64{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && (d.Name() == ".git" || d.Name() == ".cache") {
				return filepath.SkipDir
			}
			return nil
		}
		if fi, err := os.Stat(p); err == nil {
			if rel, rerr := filepath.Rel(dir, p); rerr == nil {
				local[filepath.ToSlash(rel)] = fi.Size()
			}
		}
		return nil
	})
	if len(local) != len(remote) {
		return "", nil
	}
	for name, size := range remote {
		if local[name] != size {
			return "", nil
		}
	}
	if configOID != "" {
		data, err := os.ReadFile(filepath.Join(dir, "config.json"))
		if err != nil {
			return "", nil
		}
		sum := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(data))), data...))
		if fmt.Sprintf("%x", sum) != configOID {
			return "", nil
		}
	}
	return head, nil
}

// hfCommitDateMS returns the publication date (unix ms) of one HF
// commit: the /commits/<sha> listing starts at that commit.
func hfCommitDateMS(ctx context.Context, repo, revision, token string) (int64, error) {
	var commits []struct {
		ID   string `json:"id"`
		Date string `json:"date"`
	}
	u := fmt.Sprintf("%s/%s/commits/%s", hfModelURL, repo, url.PathEscape(revision))
	if err := providerGet(ctx, u, token, &commits); err != nil {
		return 0, err
	}
	for _, c := range commits {
		if c.ID == revision {
			t, err := time.Parse(time.RFC3339, c.Date)
			if err != nil {
				return 0, err
			}
			return t.UnixMilli(), nil
		}
	}
	return 0, fmt.Errorf("commit %s not found in %s history", revision, repo)
}

// hfTreeEntry is one file of an HF repo tree listing.
type hfTreeEntry struct {
	Type string `json:"type"`
	OID  string `json:"oid"`
	Size int64  `json:"size"`
	Path string `json:"path"`
	LFS  struct {
		OID  string `json:"oid"` // sha256 of the LFS object
		Size int64  `json:"size"`
	} `json:"lfs"`
}

func (e hfTreeEntry) fileSize() int64 {
	if e.Size != 0 {
		return e.Size
	}
	return e.LFS.Size
}

// hfTree lists a repo's files at a revision (recursive).
func hfTree(ctx context.Context, repo, revision, token string) ([]hfTreeEntry, error) {
	var raw []hfTreeEntry
	u := fmt.Sprintf("%s/%s/tree/%s?recursive=true", hfModelURL, repo, url.PathEscape(revision))
	if err := providerGet(ctx, u, token, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func isHexSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// ModelUpdateFile is one file-level change between the local revision
// and the remote one.
type ModelUpdateFile struct {
	Path    string `json:"path"`
	Change  string `json:"change"` // added | modified | removed
	Size    int64  `json:"size,omitempty"`
	OldSize int64  `json:"old_size,omitempty"`
}

// ModelUpdateCommit is one provider commit in the changelog range.
type ModelUpdateCommit struct {
	OID    string `json:"oid"`
	Title  string `json:"title"`
	DateMS int64  `json:"date_ms"`
}

// ModelUpdateInfo details a pending model update for the confirmation
// modal: current vs new revision OIDs, the file-level diff between
// them, and the changelog (provider commits between the revisions).
// Diff and changelog need the current revision to be a recorded or
// resolved sha; otherwise they stay empty (DiffAvailable false) and
// only revision-level facts are reported.
type ModelUpdateInfo struct {
	Provider        string              `json:"provider"`
	Repo            string              `json:"repo"`
	CurrentRevision string              `json:"current_revision,omitempty"`
	NewRevision     string              `json:"new_revision,omitempty"`
	NewDateMS       int64               `json:"new_date_ms,omitempty"`
	DownloadedMS    int64               `json:"downloaded_ms,omitempty"`
	DiffAvailable   bool                `json:"diff_available"`
	Files           []ModelUpdateFile   `json:"files,omitempty"`
	DownloadBytes   int64               `json:"download_bytes"`
	NewFiles        int                 `json:"new_files"`
	NewBytes        int64               `json:"new_bytes"`
	Commits         []ModelUpdateCommit `json:"commits,omitempty"`
	Bounded         bool                `json:"bounded"` // changelog stops at the current revision
}

// modelScopeUpdateInfo fills the ModelScope update picture: diff the
// stored manifest against the live listing and bound the changelog
// at a commit the old manifest's files point to.
func modelScopeUpdateInfo(ctx context.Context, m store.Model, info ModelUpdateInfo, repo, token string) (ModelUpdateInfo, error) {
	entries, err := listMSFiles(ctx, repo, "master", token)
	if err != nil {
		return info, err
	}
	info.NewRevision = manifestDigest(entries)
	newByPath := map[string]msFileEntry{}
	var maxC int64
	for _, e := range entries {
		newByPath[e.Path] = e
		info.NewFiles++
		info.NewBytes += e.Size
		if e.Committed > maxC {
			maxC = e.Committed
		}
	}
	if maxC > 0 {
		info.NewDateMS = maxC * 1000
	}
	if m.Manifest == "" {
		return info, nil
	}
	old, perr := parseMSManifest(m.Manifest)
	if perr != nil {
		return info, nil
	}
	info.CurrentRevision = manifestDigest(old)
	oldByPath := map[string]msFileEntry{}
	oldRevs := map[string]bool{}
	for _, e := range old {
		oldByPath[e.Path] = e
		if e.Revision != "" {
			oldRevs[e.Revision] = true
		}
	}
	info.DiffAvailable = true
	for path, nf := range newByPath {
		of, ok := oldByPath[path]
		switch {
		case !ok:
			info.Files = append(info.Files, ModelUpdateFile{Path: path, Change: "added", Size: nf.Size})
			info.DownloadBytes += nf.Size
		case of.SHA256 != nf.SHA256 || of.Size != nf.Size:
			info.Files = append(info.Files, ModelUpdateFile{Path: path, Change: "modified", Size: nf.Size, OldSize: of.Size})
			info.DownloadBytes += nf.Size
		}
	}
	for path, of := range oldByPath {
		if _, ok := newByPath[path]; !ok {
			info.Files = append(info.Files, ModelUpdateFile{Path: path, Change: "removed", OldSize: of.Size})
		}
	}
	sort.Slice(info.Files, func(i, j int) bool { return info.Files[i].Path < info.Files[j].Path })
	var raw struct {
		Code int `json:"Code"`
		Data struct {
			Commit []struct {
				Id            string `json:"Id"`
				Message       string `json:"Message"`
				CommittedDate int64  `json:"CommittedDate"`
			} `json:"Commit"`
		} `json:"Data"`
	}
	u := fmt.Sprintf("%s/%s/commits?PageNumber=1&PageSize=50", msRepoURL, repo)
	if err := providerGet(ctx, u, token, &raw); err == nil && raw.Code == 200 {
		for _, c := range raw.Data.Commit {
			if oldRevs[c.Id] {
				info.Bounded = true
				break
			}
			if len(info.Commits) >= 50 {
				break
			}
			title := c.Message
			if i := strings.IndexByte(title, '\n'); i >= 0 {
				title = title[:i]
			}
			info.Commits = append(info.Commits, ModelUpdateCommit{OID: c.Id, Title: title, DateMS: c.CommittedDate * 1000})
		}
		if !info.Bounded && len(info.Commits) > 30 {
			info.Commits = info.Commits[:30]
		}
	}
	return info, nil
}

// ModelUpdateInfo resolves everything the update confirmation modal
// shows. The new revision is required (an error lets the UI fall back
// to the direct file picker); diff and changelog are best-effort.
func (a API) ModelUpdateInfo(modelID string) (ModelUpdateInfo, error) {
	var info ModelUpdateInfo
	m, provider, repo, err := a.modelAndRepo(modelID)
	if err != nil {
		return info, err
	}
	info.Provider = provider
	info.Repo = repo
	info.DownloadedMS = newestFileMtime(m.Path)
	info.CurrentRevision = m.Revision
	if repo == "" {
		return info, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	token := a.downloadKeys().HF
	if info.CurrentRevision == "" && provider == "huggingface" {
		if rev, rerr := resolveLocalRevision(ctx, repo, m.Path, token); rerr == nil {
			info.CurrentRevision = rev
		}
	}
	newRev, err := remoteRevision(ctx, provider, repo, token)
	if err != nil {
		return info, err
	}
	info.NewRevision = newRev
	if provider == "modelscope" {
		return modelScopeUpdateInfo(ctx, m, info, repo, a.downloadKeys().ModelScope)
	}
	if provider != "huggingface" {
		return info, nil
	}
	newTree, err := hfTree(ctx, repo, newRev, token)
	if err != nil {
		return info, err
	}
	newMap := map[string]hfTreeEntry{}
	for _, f := range newTree {
		if f.Type != "file" {
			continue
		}
		newMap[f.Path] = f
		info.NewFiles++
		info.NewBytes += f.fileSize()
	}
	if isHexSHA(info.CurrentRevision) {
		if oldTree, oerr := hfTree(ctx, repo, info.CurrentRevision, token); oerr == nil {
			oldMap := map[string]hfTreeEntry{}
			for _, f := range oldTree {
				if f.Type == "file" {
					oldMap[f.Path] = f
				}
			}
			info.DiffAvailable = true
			for path, nf := range newMap {
				of, ok := oldMap[path]
				switch {
				case !ok:
					info.Files = append(info.Files, ModelUpdateFile{Path: path, Change: "added", Size: nf.fileSize()})
					info.DownloadBytes += nf.fileSize()
				case of.OID != nf.OID || of.LFS.OID != nf.LFS.OID || of.fileSize() != nf.fileSize():
					info.Files = append(info.Files, ModelUpdateFile{Path: path, Change: "modified", Size: nf.fileSize(), OldSize: of.fileSize()})
					info.DownloadBytes += nf.fileSize()
				}
			}
			for path, of := range oldMap {
				if _, ok := newMap[path]; !ok {
					info.Files = append(info.Files, ModelUpdateFile{Path: path, Change: "removed", OldSize: of.fileSize()})
				}
			}
			sort.Slice(info.Files, func(i, j int) bool { return info.Files[i].Path < info.Files[j].Path })
		}
	}
	// changelog: commits at the new revision walking back to (but not
	// including) the current one when it appears in the list
	var rawCommits []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Date  string `json:"date"`
	}
	u := fmt.Sprintf("%s/%s/commits/%s", hfModelURL, repo, url.PathEscape(newRev))
	if err := providerGet(ctx, u, token, &rawCommits); err == nil {
		for _, c := range rawCommits {
			if info.CurrentRevision != "" && c.ID == info.CurrentRevision {
				info.Bounded = true
				break
			}
			if len(info.Commits) >= 50 {
				break
			}
			var ms int64
			if t, terr := time.Parse(time.RFC3339, c.Date); terr == nil {
				ms = t.UnixMilli()
			}
			info.Commits = append(info.Commits, ModelUpdateCommit{OID: c.ID, Title: c.Title, DateMS: ms})
		}
		if !info.Bounded && len(info.Commits) > 30 {
			info.Commits = info.Commits[:30]
		}
		for _, c := range info.Commits {
			if c.OID == newRev {
				info.NewDateMS = c.DateMS
				break
			}
		}
	}
	return info, nil
}

// ClearModelUpdate clears a model's update-available flag (used when
// the update modal proved the local revision already is the latest).
func (a API) ClearModelUpdate(modelID string) error {
	if _, _, _, err := a.modelAndRepo(modelID); err != nil {
		return err
	}
	st, err := a.store()
	if err != nil {
		return err
	}
	return st.SetModelUpdate(modelID, false)
}

// FreeSpace reports the bytes available to unprivileged users on the
// filesystem holding path (the update modal's disk guard).
func (a API) FreeSpace(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// Downloads returns every download job (progress included).
func (a API) Downloads() ([]DownloadJob, error) {
	if a.svc.dlm == nil {
		return []DownloadJob{}, nil
	}
	return a.svc.dlm.Snapshot(), nil
}

// CancelDownload stops a queued or running download (partials stay).
func (a API) CancelDownload(id string) error {
	if a.svc.dlm == nil {
		return fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.CancelDownload(id)
}

// PauseDownload pauses a queued or running download (partials stay for
// a later resume).
func (a API) PauseDownload(id string) error {
	if a.svc.dlm == nil {
		return fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.PauseDownload(id)
}

// ResumeDownload requeues a paused download (completed files skip,
// partials continue via Range).
func (a API) ResumeDownload(id string) error {
	if a.svc.dlm == nil {
		return fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.ResumeDownload(id)
}

// RetryDownload requeues a failed or cancelled download (completed files
// skip).
func (a API) RetryDownload(id string) error {
	if a.svc.dlm == nil {
		return fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.RetryDownload(id)
}

// ClearDownload drops a finished/failed/cancelled job from the history and
// deletes its partial files; complete files stay on disk.
func (a API) ClearDownload(id string) error {
	if a.svc.dlm == nil {
		return fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.ClearDownload(id)
}

// ClearCompletedDownloads drops every completed job from the history and
// returns how many were removed; other jobs and all files stay.
func (a API) ClearCompletedDownloads() (int, error) {
	if a.svc.dlm == nil {
		return 0, fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.ClearCompletedDownloads(), nil
}

// DeleteDownload drops a job from the history and, with deleteFiles, also
// removes the downloaded model directory.
func (a API) DeleteDownload(id string, deleteFiles bool) error {
	if a.svc.dlm == nil {
		return fmt.Errorf("download manager not started")
	}
	return a.svc.dlm.DeleteDownload(id, deleteFiles)
}

// msFileEntry is one file of a ModelScope listing, hashes included —
// the manifest a downloaded ModelScope model is identified by.
type msFileEntry struct {
	Path      string `json:"p"`
	Size      int64  `json:"s"`
	SHA256    string `json:"h,omitempty"`
	Revision  string `json:"r,omitempty"` // commit that last touched the file
	Committed int64  `json:"c,omitempty"` // unix seconds
}

// listMSFiles fetches the recursive ModelScope listing (blob entries
// only) at a revision ("" = master).
func listMSFiles(ctx context.Context, repo, rev, token string) ([]msFileEntry, error) {
	if rev == "" {
		rev = "master"
	}
	var raw struct {
		Code int `json:"Code"`
		Data struct {
			Files []struct {
				Type          string `json:"Type"`
				Path          string `json:"Path"`
				Size          int64  `json:"Size"`
				Sha256        string `json:"Sha256"`
				Revision      string `json:"Revision"`
				CommittedDate int64  `json:"CommittedDate"`
			} `json:"Files"`
		} `json:"Data"`
	}
	// msRepoURL already ends in /models — the repo path appends <org>/<name>
	u := fmt.Sprintf("%s/%s/repo/files?Revision=%s&Recursive=true", msRepoURL, repo, url.QueryEscape(rev))
	if err := providerGet(ctx, u, token, &raw); err != nil {
		return nil, err
	}
	if raw.Code != 200 {
		return nil, fmt.Errorf("modelscope: request failed with code %d", raw.Code)
	}
	out := []msFileEntry{}
	for _, f := range raw.Data.Files {
		// ModelScope marks files as "blob", directories as "tree"
		if f.Type != "file" && f.Type != "blob" {
			continue
		}
		out = append(out, msFileEntry{Path: f.Path, Size: f.Size, SHA256: f.Sha256, Revision: f.Revision, Committed: f.CommittedDate})
	}
	return out, nil
}

// manifestDigest identifies a ModelScope file set: sha256 over the
// sorted path/size/hash lines. Stable across listing orderings.
func manifestDigest(entries []msFileEntry) string {
	sorted := append([]msFileEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	for _, e := range sorted {
		fmt.Fprintf(h, "%s\x00%d\x00%s\n", e.Path, e.Size, e.SHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// parseMSManifest decodes a stored manifest (see msFileEntry).
func parseMSManifest(s string) ([]msFileEntry, error) {
	var entries []msFileEntry
	err := json.Unmarshal([]byte(s), &entries)
	return entries, err
}

// listProviderFiles is the token-explicit core (the download manager
// passes the per-provider token it resolved itself). Empty revision =
// the provider's default branch (main / master).
func listProviderFiles(provider string, repo string, revision string, token string) ([]ProviderFile, error) {
	rev := revision
	if rev == "" {
		rev = "main"
		if provider == "modelscope" {
			rev = "master"
		}
	}
	switch provider {
	case "huggingface":
		var raw []struct {
			Type string `json:"type"`
			Size int64  `json:"size"`
			Path string `json:"path"`
			LFS  struct {
				OID string `json:"oid"` // sha256 of the LFS object
			} `json:"lfs"`
		}
		// hfModelURL already ends in /api/models — do not add another /models
		url := fmt.Sprintf("%s/%s/tree/%s?recursive=true", hfModelURL, repo, url.PathEscape(rev))
		if err := providerGet(context.Background(), url, token, &raw); err != nil {
			return nil, err
		}
		out := []ProviderFile{}
		for _, f := range raw {
			if f.Type != "file" {
				continue
			}
			out = append(out, ProviderFile{Path: f.Path, Size: f.Size, SHA256: f.LFS.OID})
		}
		return out, nil
	case "modelscope":
		entries, err := listMSFiles(context.Background(), repo, rev, token)
		if err != nil {
			return nil, err
		}
		out := []ProviderFile{}
		for _, e := range entries {
			out = append(out, ProviderFile{Path: e.Path, Size: e.Size, SHA256: e.SHA256})
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown provider: %s", provider)
	}
}
