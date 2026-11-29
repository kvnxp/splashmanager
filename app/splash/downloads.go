package splash

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
