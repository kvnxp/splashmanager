package splash

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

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
func (a API) DownloadFiles(provider, repo, destFolder, revision string, paths []string) (string, error) {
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
	return a.svc.dlm.Enqueue(provider, repo, destFolder, revision, paths)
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
		entry := ModelUpdate{ID: m.ID, Provider: provider, Repo: repo, CurrentRevision: m.Revision}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		rev, err := remoteRevision(ctx, provider, repo, a.downloadKeys().HF)
		cancel()
		if err != nil {
			entry.Error = err.Error()
			out = append(out, entry)
			continue
		}
		entry.Revision = rev
		entry.Available = m.Revision == "" || m.Revision != entry.Revision
		_ = st.SetModelUpdate(m.ID, entry.Available)
		out = append(out, entry)
	}
	return out, nil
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
		var raw struct {
			Code int `json:"Code"`
			Data struct {
				Files []struct {
					Type string `json:"Type"`
					Path string `json:"Path"`
					Size int64  `json:"Size"`
				} `json:"Files"`
			} `json:"Data"`
		}
		// msRepoURL already ends in /models — the repo path appends <org>/<name>
		url := fmt.Sprintf("%s/%s/repo/files?Revision=%s&Recursive=true", msRepoURL, repo, url.QueryEscape(rev))
		if err := providerGet(context.Background(), url, token, &raw); err != nil {
			return nil, err
		}
		if raw.Code != 200 {
			return nil, fmt.Errorf("modelscope: request failed with code %d", raw.Code)
		}
		out := []ProviderFile{}
		for _, f := range raw.Data.Files {
			// ModelScope marks files as "blob", directories as "tree"
			if f.Type != "file" && f.Type != "blob" {
				continue
			}
			out = append(out, ProviderFile{Path: f.Path, Size: f.Size})
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown provider: %s", provider)
	}
}
