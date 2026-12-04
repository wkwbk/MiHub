package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestProbeCoresEndpoints(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewMasterServer("worker-tok", "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	// Create a fake installed xray version in <dataDir>/bin/xray/v25.3.6/
	binName := "xray"
	if os.PathSeparator == '\\' {
		binName = "xray.exe"
	}
	fakeXray := filepath.Join(dataDir, "bin", "xray", "v25.3.6", binName)
	if err := os.MkdirAll(filepath.Dir(fakeXray), 0o755); err != nil {
		t.Fatalf("mkdir fake xray: %v", err)
	}
	if err := os.WriteFile(fakeXray, []byte("fake"), 0o755); err != nil {
		t.Fatalf("write fake xray: %v", err)
	}

	// 1. Wire global GitHub config provider & GET /api/v1/probe/cores
	srv.SetGitHubConfigProvider(func() (string, string) {
		return "secret-tok", "https://gh-proxy.example.com/"
	})
	rec := httptest.NewRecorder()
	srv.ServeInProcessPanel(rec, httptest.NewRequest(http.MethodGet, "/api/v1/probe/cores", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/probe/cores failed: %d %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("secret-tok")) {
		t.Fatalf("status response must not leak token")
	}
	var stResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &stResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if stResp["success"] != true || stResp["hasGithubToken"] != true || stResp["githubProxy"] != "https://gh-proxy.example.com/" {
		t.Fatalf("unexpected status payload: %+v", stResp)
	}

	// 2. Legacy PUT /api/v1/probe/cores/settings is removed (404)
	settingsBody := bytes.NewBufferString(`{"githubProxy":"https://gh-proxy.example.com/","githubToken":"secret-tok"}`)
	setRec := httptest.NewRecorder()
	srv.ServeInProcessPanel(setRec, httptest.NewRequest(http.MethodPut, "/api/v1/probe/cores/settings", settingsBody))
	if setRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for removed legacy core settings endpoint, got %d %s", setRec.Code, setRec.Body.String())
	}

	// 3. POST /api/v1/probe/cores/activate
	actRec := httptest.NewRecorder()
	srv.ServeInProcessPanel(actRec, httptest.NewRequest(http.MethodPost, "/api/v1/probe/cores/activate", bytes.NewBufferString(`{"engine":"xray","version":"v25.3.6"}`)))
	if actRec.Code != http.StatusOK {
		t.Fatalf("POST activate failed: %d %s", actRec.Code, actRec.Body.String())
	}

	// 4. POST /api/v1/probe/cores/uninstall
	uninstRec := httptest.NewRecorder()
	srv.ServeInProcessPanel(uninstRec, httptest.NewRequest(http.MethodPost, "/api/v1/probe/cores/uninstall", bytes.NewBufferString(`{"engine":"xray","version":"v25.3.6"}`)))
	if uninstRec.Code != http.StatusOK {
		t.Fatalf("POST uninstall failed: %d %s", uninstRec.Code, uninstRec.Body.String())
	}
}
