package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
)

func TestResolveDataDirPrecedence(t *testing.T) {
	fakeCfgDir := func() (string, error) {
		return filepath.Join("/tmp", "user-config"), nil
	}

	if got := resolveDataDir("  ./custom-flag  ", "/env/dir", fakeCfgDir); got != filepath.Clean("./custom-flag") {
		t.Fatalf("expected flag to win, got %q", got)
	}
	if got := resolveDataDir("", "  /env/dir  ", fakeCfgDir); got != filepath.Clean("/env/dir") {
		t.Fatalf("expected env to win, got %q", got)
	}
	if got := resolveDataDir("", "", fakeCfgDir); got != filepath.Join("/tmp", "user-config", "MiHub") {
		t.Fatalf("expected UserConfigDir/MiHub, got %q", got)
	}
	if got := resolveDataDir("", "", func() (string, error) { return "", errors.New("no config dir") }); got != defaultDesktopFallbackDir {
		t.Fatalf("expected fallback %q, got %q", defaultDesktopFallbackDir, got)
	}
}

func TestGenerateDesktopTokenAndBootstrapURL(t *testing.T) {
	tok1, err := generateDesktopToken()
	if err != nil {
		t.Fatalf("generateDesktopToken 1: %v", err)
	}
	tok2, err := generateDesktopToken()
	if err != nil {
		t.Fatalf("generateDesktopToken 2: %v", err)
	}
	if len(tok1) != 64 || len(tok2) != 64 {
		t.Fatalf("expected 64 hex chars, got %d and %d", len(tok1), len(tok2))
	}
	if tok1 == tok2 {
		t.Fatalf("expected unique tokens, got duplicate %q", tok1)
	}

	u := buildBootstrapURL("http://127.0.0.1:45678/", tok1)
	want := "http://127.0.0.1:45678/_desktop/bootstrap?token=" + tok1
	if u != want {
		t.Fatalf("expected %q, got %q", want, u)
	}
}

func TestDesktopAppLifecycleAndBootstrapIntegration(t *testing.T) {
	dataDir := t.TempDir()
	tok, err := generateDesktopToken()
	if err != nil {
		t.Fatalf("generateDesktopToken: %v", err)
	}

	opts := newDesktopAppOptions(dataDir, "", tok, "test-desktop")
	if opts.ListenAddr != "127.0.0.1:0" || opts.AuthMode != app.AuthModeDual || opts.DesktopToken != tok {
		t.Fatalf("unexpected desktop app options: %+v", opts)
	}

	instance := app.New(opts)
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	baseURL := instance.BaseURL()
	if !strings.HasPrefix(baseURL, "http://127.0.0.1:") {
		t.Fatalf("expected loopback baseURL, got %q", baseURL)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	bootURL := buildBootstrapURL(baseURL, tok)
	bootResp, err := client.Get(bootURL)
	if err != nil {
		t.Fatalf("GET bootstrapURL: %v", err)
	}
	bootResp.Body.Close()
	if bootResp.StatusCode != http.StatusFound || bootResp.Header.Get("Location") != "/" {
		t.Fatalf("expected 302 -> /, got %d %q", bootResp.StatusCode, bootResp.Header.Get("Location"))
	}

	dataResp, err := client.Get(baseURL + "/api/data")
	if err != nil {
		t.Fatalf("GET /api/data: %v", err)
	}
	var payload map[string]any
	_ = json.NewDecoder(dataResp.Body).Decode(&payload)
	dataResp.Body.Close()
	if dataResp.StatusCode != http.StatusOK || payload["authenticated"] == false || payload["resources"] == nil {
		t.Fatalf("expected authenticated /api/data after bootstrap, got %d %+v", dataResp.StatusCode, payload)
	}

	http.DefaultClient.CloseIdleConnections()
	client.CloseIdleConnections()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := instance.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("app.Shutdown: %v", err)
	}

	if _, err := http.Get(baseURL + "/api/data"); err == nil {
		t.Fatalf("expected listener to be closed after Shutdown")
	}
}
