package main

import (
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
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

	if u := buildBootstrapURL("http://127.0.0.1:45678/", tok1); u != "http://127.0.0.1:45678/_desktop/bootstrap?nonce="+tok1 {
		t.Fatalf("unexpected bootstrap URL: %q", u)
	}
}

func TestResolveDesktopListenAddrFallbackWhenOccupied(t *testing.T) {
	// Free port: bind and release an ephemeral port, then verify it is accepted.
	freeLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen free port: %v", err)
	}
	freeAddr := freeLn.Addr().String()
	_ = freeLn.Close()

	if got := resolveDesktopListenAddr(freeAddr); got != freeAddr {
		t.Fatalf("expected free addr %q to be preserved, got %q", freeAddr, got)
	}

	// Occupied port: keep listener open and verify fallback to ephemeral port.
	busyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen busy port: %v", err)
	}
	defer busyLn.Close()

	if got := resolveDesktopListenAddr(busyLn.Addr().String()); got != "127.0.0.1:0" {
		t.Fatalf("expected fallback %q for occupied addr, got %q", "127.0.0.1:0", got)
	}
}

func TestDesktopURLAndThemeHelpers(t *testing.T) {
	const base = "http://127.0.0.1:18992"

	if isExternalWebURL("http://127.0.0.1:18992/panel/settings", base) {
		t.Fatalf("expected same-origin local URL not to be external")
	}
	if !isExternalWebURL("https://github.com/wkwbk/MiHub", base) {
		t.Fatalf("expected GitHub URL to be external")
	}
	if isExternalWebURL("mailto:test@example.com", base) {
		t.Fatalf("expected non-http(s) URL not to be treated as external web URL")
	}
	if isExternalWebURL("/panel", base) {
		t.Fatalf("expected relative URL not to be external")
	}

	if got := themeSourceForColor(color.NRGBA{R: 0x0f, G: 0x17, B: 0x2a, A: 0xff}); got != mygo.ThemeDark {
		t.Fatalf("expected dark theme source for dark color, got %q", got)
	}
	if got := themeSourceForColor(color.NRGBA{R: 0xf8, G: 0xfa, B: 0xfc, A: 0xff}); got != mygo.ThemeLight {
		t.Fatalf("expected light theme source for light color, got %q", got)
	}
}

func TestDesktopAppLifecycleAndBootstrapIntegration(t *testing.T) {
	dataDir := t.TempDir()
	tok, err := generateDesktopToken()
	if err != nil {
		t.Fatalf("generateDesktopToken: %v", err)
	}

	opts := newDesktopAppOptions(dataDir, "", tok, " /custom/sing-box ", " /custom/xray ", "test-desktop")
	if (opts.ListenAddr != defaultDesktopListenAddr && opts.ListenAddr != "127.0.0.1:0") || opts.Mode != app.AppModeDesktop || opts.AuthMode != app.AuthModeDual || opts.DesktopToken != tok || opts.ProbeCoreBin != "/custom/sing-box" || opts.ProbeXrayBin != "/custom/xray" {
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

	nonce, err := instance.AuthService().IssueDesktopBootstrapNonce()
	if err != nil {
		t.Fatalf("IssueDesktopBootstrapNonce: %v", err)
	}
	bootURL := buildBootstrapURL(baseURL, nonce)
	bootResp, err := client.Get(bootURL)
	if err != nil {
		t.Fatalf("GET bootstrapURL: %v", err)
	}
	bootResp.Body.Close()
	if bootResp.StatusCode != http.StatusFound || bootResp.Header.Get("Location") != "/panel/dashboard" {
		t.Fatalf("expected 302 -> /panel/dashboard, got %d %q", bootResp.StatusCode, bootResp.Header.Get("Location"))
	}

	// Second use of the same bootstrap nonce must be rejected (401).
	replayResp, err := client.Get(bootURL)
	if err != nil {
		t.Fatalf("replay GET bootstrapURL: %v", err)
	}
	replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bootstrap nonce replay, got %d", replayResp.StatusCode)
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

func TestReportFatalErrorWritesLogAndInvokesDialog(t *testing.T) {
	origDialog := showNativeErrorDialogFunc
	t.Cleanup(func() {
		showNativeErrorDialogFunc = origDialog
	})

	dataDir := t.TempDir()
	fallbackDir := t.TempDir()

	// Primary log write into <dataDir>/desktop.log
	primaryErr := errors.New("checksum mismatch")
	logPath := writeFatalErrorLog(dataDir, fallbackDir, "初始化后端服务或数据库失败", primaryErr)
	wantPrimary := filepath.Join(dataDir, desktopLogFileName)
	if logPath != wantPrimary {
		t.Fatalf("expected primary log path %q, got %q", wantPrimary, logPath)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read primary log: %v", err)
	}
	if !strings.Contains(string(raw), "初始化后端服务或数据库失败: checksum mismatch") {
		t.Fatalf("unexpected primary log content: %q", string(raw))
	}

	// Fallback log write when dataDir is a file (unwritable as directory)
	blockedDataDir := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockedDataDir, []byte("x"), 0o600); err != nil {
		t.Fatalf("create blocking file: %v", err)
	}
	fallbackPath := writeFatalErrorLog(blockedDataDir, fallbackDir, "创建数据目录失败", errors.New("not a directory"))
	wantFallback := filepath.Join(fallbackDir, fallbackDesktopLogFileName)
	if fallbackPath != wantFallback {
		t.Fatalf("expected fallback log path %q, got %q", wantFallback, fallbackPath)
	}
	fallbackRaw, err := os.ReadFile(fallbackPath)
	if err != nil {
		t.Fatalf("read fallback log: %v", err)
	}
	if !strings.Contains(string(fallbackRaw), "创建数据目录失败: not a directory") {
		t.Fatalf("unexpected fallback log content: %q", string(fallbackRaw))
	}

	// Fallback log write when dataDir is empty
	emptyDirFallback := writeFatalErrorLog("", fallbackDir, "启动桌面窗口失败", errors.New("webview missing"))
	if emptyDirFallback != wantFallback {
		t.Fatalf("expected fallback log path %q for empty dataDir, got %q", wantFallback, emptyDirFallback)
	}

	// reportFatalError logs and invokes native dialog stub with title, stage, error, and log path
	var gotTitle, gotMessage string
	showNativeErrorDialogFunc = func(title, message string) {
		gotTitle = title
		gotMessage = message
	}
	reportDir := t.TempDir()
	reportFatalError(reportDir, "初始化后端服务或数据库失败", errors.New("db locked"))

	if gotTitle != "MiHub 启动失败" {
		t.Fatalf("expected dialog title %q, got %q", "MiHub 启动失败", gotTitle)
	}
	wantReportLog := filepath.Join(reportDir, desktopLogFileName)
	for _, substr := range []string{"初始化后端服务或数据库失败", "db locked", wantReportLog} {
		if !strings.Contains(gotMessage, substr) {
			t.Fatalf("expected dialog message %q to contain %q", gotMessage, substr)
		}
	}
}
