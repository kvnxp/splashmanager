package splash

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ModelEntry is one model from a download provider's list (HuggingFace or
// ModelScope); the Download view renders it.
type ModelEntry struct {
	ID        string `json:"id"`
	Sub       string `json:"sub"` // secondary line (task/pipeline, license)
	Size      int64  `json:"size"` // bytes, 0 when the provider does not report it
	Downloads int64  `json:"downloads"`
}

// DownloadKeys are the provider tokens (empty = unset). Public models list
// without a token; a token adds private repos and higher rate limits.
type DownloadKeys struct {
	HF         string `json:"hf"`
	ModelScope string `json:"modelscope"`
}

var (
	// test-overridable, as githubLatestURL
	hfModelURL = "https://huggingface.co/api/models"
	msModelURL = "https://modelscope.cn/openapi/v1/models"
	hfFileURL  = "https://huggingface.co"
	msFileURL  = "https://modelscope.cn"
)

const providerLimit = 50

var providerHTTP = &http.Client{Timeout: 20 * time.Second}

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
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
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

// ListHFModels returns one page of HuggingFace models, most-downloaded first.
func (a API) ListHFModels() ([]ModelEntry, error) {
	var raw []struct {
		ID        string   `json:"id"`
		Pipeline  string   `json:"pipeline_tag"`
		Downloads int64    `json:"downloads"`
		Tags      []string `json:"tags"`
	}
	url := fmt.Sprintf("%s?limit=%d&sort=downloads", hfModelURL, providerLimit)
	if err := providerGet(context.Background(), url, a.downloadKeys().HF, &raw); err != nil {
		return nil, err
	}
	out := make([]ModelEntry, 0, len(raw))
	for _, m := range raw {
		sub := m.Pipeline
		if sub == "" {
			for _, t := range m.Tags {
				if strings.HasPrefix(t, "license:") {
					sub = strings.TrimPrefix(t, "license:")
					break
				}
			}
		}
		out = append(out, ModelEntry{ID: m.ID, Sub: sub, Downloads: m.Downloads})
	}
	return out, nil
}

// ListModelScopeModels returns one page of ModelScope models, most-downloaded first.
func (a API) ListModelScopeModels() ([]ModelEntry, error) {
	var raw struct {
		Success bool `json:"success"`
		Data    struct {
			Models []struct {
				ID        string   `json:"id"`
				License   string   `json:"license"`
				Downloads int64    `json:"downloads"`
				FileSize  int64    `json:"file_size"`
				Tasks     []string `json:"tasks"`
			} `json:"models"`
		} `json:"data"`
	}
	url := fmt.Sprintf("%s?page_size=%d&page_number=1&sort=downloads", msModelURL, providerLimit)
	if err := providerGet(context.Background(), url, a.downloadKeys().ModelScope, &raw); err != nil {
		return nil, err
	}
	if !raw.Success {
		return nil, fmt.Errorf("modelscope: request not successful")
	}
	out := make([]ModelEntry, 0, len(raw.Data.Models))
	for _, m := range raw.Data.Models {
		sub := strings.Join(m.Tasks, ", ")
		if m.License != "" {
			if sub != "" {
				sub += " · "
			}
			sub += m.License
		}
		out = append(out, ModelEntry{ID: m.ID, Sub: sub, Size: m.FileSize, Downloads: m.Downloads})
	}
	return out, nil
}

// ProviderFile is one file inside a provider model repo.
type ProviderFile struct {
	Path string `json:"Path"`
	Size int64  `json:"Size"`
}

// ListProviderFiles returns the files of one provider model repo (only
// files; directories are skipped).
func (a API) ListProviderFiles(provider string, repo string) ([]ProviderFile, error) {
	switch provider {
	case "huggingface":
		var raw []struct {
			Type string `json:"type"`
			Size int64  `json:"size"`
			Path string `json:"path"`
		}
		url := fmt.Sprintf("%s/models/%s/tree/main?recursive=true", hfModelURL, repo)
		if err := providerGet(context.Background(), url, a.downloadKeys().HF, &raw); err != nil {
			return nil, err
		}
		out := []ProviderFile{}
		for _, f := range raw {
			if f.Type != "file" {
				continue
			}
			out = append(out, ProviderFile{Path: f.Path, Size: f.Size})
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
		url := fmt.Sprintf("%s/models/%s/repo/files?Revision=master&Recursive=true", msModelURL, repo)
		if err := providerGet(context.Background(), url, a.downloadKeys().ModelScope, &raw); err != nil {
			return nil, err
		}
		if raw.Code != 200 {
			return nil, fmt.Errorf("modelscope: request failed with code %d", raw.Code)
		}
		out := []ProviderFile{}
		for _, f := range raw.Data.Files {
			if f.Type != "file" {
				continue
			}
			out = append(out, ProviderFile{Path: f.Path, Size: f.Size})
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown provider: %s", provider)
	}
}

// DownloadModel downloads every file of a provider model repo into destDir.
func (a API) DownloadModel(provider string, repo string, destDir string) error {
	files, err := a.ListProviderFiles(provider, repo)
	if err != nil {
		return err
	}
	token := a.downloadKeys().HF
	for _, f := range files {
		fileURL := hfFileURL + "/" + repo + "/resolve/main/" + f.Path
		if provider == "modelscope" {
			fileURL = msFileURL + "/api/v1/models/" + repo + "/repo?Revision=master&FilePath=" + url.QueryEscape(f.Path)
		}
		target := filepath.Join(destDir, filepath.FromSlash(f.Path))
		if err := downloadFileTo(context.Background(), token, fileURL, target); err != nil {
			return err
		}
	}
	return nil
}

// downloadFileTo fetches one provider file (token-gated) and writes it to target.
func downloadFileTo(ctx context.Context, token string, fileURL string, target string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := providerHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("provider file: HTTP %d", resp.StatusCode)
	}
	return copyToFile(resp.Body, target)
}

// copyToFile streams the response body into target (creating parent dirs).
func copyToFile(r io.Reader, target string) error {
	if dir := filepath.Dir(target); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.Create(target)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := io.Copy(f, r); err != nil {
		return err
	}
	return f.Close()
}
