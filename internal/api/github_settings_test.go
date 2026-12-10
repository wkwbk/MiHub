package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
)

type ghRoundTripFunc func(*http.Request) (*http.Response, error)

func (f ghRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestGlobalGitHubSettingsAndIntegration(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	instance := startTestMaster(t)
	base := "http://" + instance.Addr().String()

	var capturedAuth string
	instance.Router().ConfigureTestNetwork(api.NetworkTestConfig{
		Outbound: netutil.OutboundPolicy{
			AllowPrivate: true,
			Transport: ghRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				capturedAuth = req.Header.Get("Authorization")
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"tag_name":"v1.2.3","html_url":"https://github.com/wkwbk/MiHub/releases/tag/v1.2.3"}`)),
				}, nil
			}),
		},
	})

	// 1. Invalid proxy URL is rejected with 400.
	code, _ := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"github": map[string]any{
			"proxy": "not-a-valid-url",
		},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid github.proxy, got %d", code)
	}

	// 2. Save valid github.token & github.proxy -> redacted response.
	code, saveResp := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"github": map[string]any{
			"token": "ghp_global_secret_999",
			"proxy": "https://gh-proxy.example.com/",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("save github settings failed: %d %+v", code, saveResp)
	}
	saveData, _ := saveResp["data"].(map[string]any)
	saveGH, _ := saveData["github"].(map[string]any)
	if saveGH["hasToken"] != true || saveGH["token"] != "" || saveGH["proxy"] != "https://gh-proxy.example.com/" {
		t.Fatalf("unexpected redacted github settings: %+v", saveGH)
	}

	// 3. CoreManager status via /api/agent/probe/cores immediately reflects global GitHub settings.
	code, coreStatus := doAdminJSON(t, base, http.MethodGet, "/api/agent/probe/cores", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/agent/probe/cores failed: %d %+v", code, coreStatus)
	}
	if coreStatus["hasGithubToken"] != true || coreStatus["githubProxy"] != "https://gh-proxy.example.com/" {
		t.Fatalf("CoreManager did not pick up global github settings: %+v", coreStatus)
	}

	// 4. Legacy /api/agent/probe/cores/settings is removed (404).
	code, _ = doAdminJSON(t, base, http.MethodPut, "/api/agent/probe/cores/settings", map[string]any{
		"githubProxy": "https://legacy.example.com/",
		"githubToken": "legacy-tok",
	})
	if code != http.StatusNotFound {
		t.Fatalf("expected 404 for removed legacy core settings endpoint, got %d", code)
	}

	// 5. /api/github/release uses global github.token.
	code, relResp := doAdminJSON(t, base, http.MethodGet, "/api/github/release?repo=wkwbk/MiHub", nil)
	if code != http.StatusOK || relResp["tag_name"] != "v1.2.3" {
		t.Fatalf("GET /api/github/release failed: %d %+v", code, relResp)
	}
	if capturedAuth != "Bearer ghp_global_secret_999" {
		t.Fatalf("expected Authorization Bearer global token, got %q", capturedAuth)
	}

	// 6. Blank token on subsequent save preserves existing token.
	code, updateResp := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"github": map[string]any{
			"token": "",
			"proxy": "https://gh-proxy2.example.com/",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("update proxy failed: %d %+v", code, updateResp)
	}
	updateData, _ := updateResp["data"].(map[string]any)
	updateGH, _ := updateData["github"].(map[string]any)
	if updateGH["hasToken"] != true || updateGH["proxy"] != "https://gh-proxy2.example.com/" {
		t.Fatalf("expected preserved token and updated proxy, got %+v", updateGH)
	}

	// 7. clearToken clears saved token.
	code, clearResp := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"github": map[string]any{
			"clearToken": true,
			"proxy":      "",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("clear github token failed: %d %+v", code, clearResp)
	}
	clearData, _ := clearResp["data"].(map[string]any)
	clearGH, _ := clearData["github"].(map[string]any)
	if clearGH["hasToken"] != false || clearGH["proxy"] != "" {
		t.Fatalf("expected cleared github config, got %+v", clearGH)
	}

	// 8. /api/data must omit github settings.
	code, dataResp := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d %+v", code, dataResp)
	}
	dataObj, _ := dataResp["data"].(map[string]any)
	cfgObj, _ := dataObj["config"].(map[string]any)
	if _, exists := cfgObj["github"]; exists {
		t.Fatalf("/api/data must omit github settings")
	}
}
