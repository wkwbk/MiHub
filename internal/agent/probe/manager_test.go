package probe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoreManagerManagedPrecedenceAndLifecycle(t *testing.T) {
	origExe := executablePathFunc
	origLookPath := lookPathFunc
	origGOOS := targetGOOS
	t.Cleanup(func() {
		executablePathFunc = origExe
		lookPathFunc = origLookPath
		targetGOOS = origGOOS
	})

	targetGOOS = "linux"
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	exePath := filepath.Join(root, "app", "mihub-desktop")
	bundledXray := filepath.Join(root, "app", "bin", "xray")
	managedXray := filepath.Join(dataDir, "bin", "xray", "v25.3.6", "xray")

	for _, p := range []string{bundledXray, managedXray} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, []byte("fake"), 0o755); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	executablePathFunc = func() (string, error) { return exePath, nil }
	lookPathFunc = func(string) (string, error) { return "", errors.New("not found") }

	mgr := NewCoreManager(dataDir, "", "")

	// Default (no active managed version) picks bundled
	if got := mgr.DetectEngine(EngineXray); got.Source != "bundled" || got.Path != bundledXray {
		t.Fatalf("expected bundled xray, got %+v", got)
	}

	// Activate managed version -> wins over bundled
	if err := mgr.ActivateVersion(EngineXray, "v25.3.6"); err != nil {
		t.Fatalf("ActivateVersion failed: %v", err)
	}
	if got := mgr.DetectEngine(EngineXray); got.Source != "managed" || got.Path != managedXray || got.Version != "v25.3.6" {
		t.Fatalf("expected managed xray v25.3.6, got %+v", got)
	}

	// Settings never leak token plaintext in Status()
	if err := mgr.UpdateSettings("https://gh-proxy.example.com/", "ghp_secret_123", true); err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	st := mgr.Status()
	if !st.HasGitHubToken || st.GitHubProxy != "https://gh-proxy.example.com/" {
		t.Fatalf("unexpected core manager status: %+v", st)
	}
	rawStatus, _ := json.Marshal(st)
	if strings.Contains(string(rawStatus), "ghp_secret_123") {
		t.Fatalf("Status() leaked github token plaintext")
	}

	// Uninstall active version resets back to bundled
	if err := mgr.UninstallVersion(EngineXray, "v25.3.6"); err != nil {
		t.Fatalf("UninstallVersion failed: %v", err)
	}
	if got := mgr.DetectEngine(EngineXray); got.Source != "bundled" || got.Path != bundledXray {
		t.Fatalf("expected fallback to bundled xray after uninstall, got %+v", got)
	}
}

func TestCoreManagerListRemoteReleasesWithTokenAndCache(t *testing.T) {
	var authHeader string
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		authHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"tag_name":"v1.15.0-alpha.1","name":"v1.15.0-alpha.1","prerelease":true,"draft":false,"published_at":"2026-12-01T00:00:00Z"},
			{"tag_name":"v1.14.7","name":"v1.14.7","prerelease":false,"draft":false,"published_at":"2026-11-20T00:00:00Z"}
		]`))
	}))
	defer srv.Close()

	mgr := NewCoreManager(t.TempDir(), "", "")
	mgr.apiBaseURL = srv.URL
	if err := mgr.UpdateSettings("", "test-gh-token", true); err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}

	// Without prerelease
	stable, err := mgr.ListRemoteReleases(context.Background(), EngineSingBox, false, true)
	if err != nil {
		t.Fatalf("ListRemoteReleases stable failed: %v", err)
	}
	if authHeader != "Bearer test-gh-token" {
		t.Fatalf("expected Authorization Bearer header, got %q", authHeader)
	}
	if len(stable) != 1 || stable[0].Tag != "v1.14.7" {
		t.Fatalf("expected only v1.14.7 stable release, got %+v", stable)
	}

	// With prerelease should hit cache (hits stays 1)
	all, err := mgr.ListRemoteReleases(context.Background(), EngineSingBox, true, false)
	if err != nil {
		t.Fatalf("ListRemoteReleases prerelease failed: %v", err)
	}
	if hits != 1 || len(all) != 2 {
		t.Fatalf("expected 1 HTTP hit (cached) and 2 releases, got hits=%d len=%d", hits, len(all))
	}
}
