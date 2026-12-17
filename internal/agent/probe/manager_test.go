package probe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCoreManagerManagedPrecedenceAndLifecycle(t *testing.T) {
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

	mgr := NewCoreManager(dataDir, "", "")
	mgr.detectOpts = DetectOptions{
		TargetGOOS:     "linux",
		ExecutablePath: func() (string, error) { return exePath, nil },
		LookPath:       func(string) (string, error) { return "", errors.New("not found") },
	}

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

	// Global GitHub provider never leaks token plaintext in Status()
	mgr.SetGitHubConfigProvider(func() (string, string) {
		return "ghp_secret_123", "https://gh-proxy.example.com/"
	})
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
	var reqPath string
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		authHeader = r.Header.Get("Authorization")
		reqPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/graphql" {
			_, _ = w.Write([]byte(`{"data":{"repository":{"releases":{"nodes":[
				{"tagName":"v26.9.30","name":"Xray-core v26.9.30","isPrerelease":true,"isDraft":false,"publishedAt":"2026-09-30T00:00:00Z"},
				{"tagName":"v26.10.21","name":"Xray-core v26.10.21","isPrerelease":false,"isDraft":false,"publishedAt":"2026-10-21T00:00:00Z"}
			]}}}}`))
			return
		}
		_, _ = w.Write([]byte(`[
			{"name":"v1.15.0-alpha.1"},
			{"name":"v1.14.7"}
		]`))
	}))
	defer srv.Close()

	// 1. With token -> uses GraphQL and accurately filters Xray prereleases without '-' in tag name.
	mgr := NewCoreManager(t.TempDir(), "", "")
	mgr.apiBaseURL = srv.URL
	mgr.SetGitHubConfigProvider(func() (string, string) {
		return "test-gh-token", ""
	})

	stable, err := mgr.ListRemoteReleases(context.Background(), EngineXray, false, true)
	if err != nil {
		t.Fatalf("ListRemoteReleases stable failed: %v", err)
	}
	if reqPath != "/graphql" {
		t.Fatalf("expected /graphql endpoint when token is configured, got %q", reqPath)
	}
	if authHeader != "Bearer test-gh-token" {
		t.Fatalf("expected Authorization Bearer header, got %q", authHeader)
	}
	if len(stable) != 1 || stable[0].Tag != "v26.10.21" || stable[0].Prerelease {
		t.Fatalf("expected only v26.10.21 stable release, got %+v", stable)
	}

	// With prerelease should hit cache (hits stays 1)
	all, err := mgr.ListRemoteReleases(context.Background(), EngineXray, true, false)
	if err != nil {
		t.Fatalf("ListRemoteReleases prerelease failed: %v", err)
	}
	if hits != 1 || len(all) != 2 || !all[0].Prerelease {
		t.Fatalf("expected 1 HTTP hit (cached) and 2 releases with prerelease flag, got hits=%d all=%+v", hits, all)
	}

	// 2. Without token -> falls back to /tags endpoint.
	t.Setenv("GITHUB_TOKEN", "")
	mgrNoTok := NewCoreManager(t.TempDir(), "", "")
	mgrNoTok.apiBaseURL = srv.URL
	noTokStable, err := mgrNoTok.ListRemoteReleases(context.Background(), EngineSingBox, false, true)
	if err != nil {
		t.Fatalf("ListRemoteReleases without token failed: %v", err)
	}
	if reqPath != "/repos/SagerNet/sing-box/tags" {
		t.Fatalf("expected /tags fallback without token, got %q", reqPath)
	}
	if len(noTokStable) != 1 || noTokStable[0].Tag != "v1.14.7" {
		t.Fatalf("expected only v1.14.7 stable release from tags fallback, got %+v", noTokStable)
	}
}

func TestDownloadFileResumesAfterUnexpectedEOF(t *testing.T) {
	fullPayload := strings.Repeat("0123456789abcdef", 1024) // 16 KiB
	cutAt := 4096
	var attempts int
	var gotRangeHeader string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Content-Length", "16384")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(fullPayload[:cutAt]))
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			// Drop connection early to trigger unexpected EOF on the client.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		gotRangeHeader = r.Header.Get("Range")
		w.Header().Set("Content-Range", "bytes 4096-16383/16384")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte(fullPayload[cutAt:]))
	}))
	defer srv.Close()

	mgr := NewCoreManager(t.TempDir(), "", "")
	dst := filepath.Join(t.TempDir(), "core.zip")
	n, err := mgr.downloadFile(context.Background(), srv.URL+"/asset.zip", dst, "", false)
	if err != nil {
		t.Fatalf("downloadFile resume failed: %v", err)
	}
	if attempts != 2 || gotRangeHeader != "bytes=4096-" {
		t.Fatalf("expected 2 attempts with Range=bytes=4096-, got attempts=%d range=%q", attempts, gotRangeHeader)
	}
	if n != int64(len(fullPayload)) {
		t.Fatalf("expected %d bytes, got %d", len(fullPayload), n)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if string(got) != fullPayload {
		t.Fatalf("downloaded file content mismatch after resume")
	}
}

func TestVerifyXrayDigestFailsClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing.dgst":
			http.NotFound(w, r)
		case "/badformat.dgst":
			_, _ = w.Write([]byte("not a valid digest"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	archive := filepath.Join(t.TempDir(), "xray.zip")
	if err := os.WriteFile(archive, []byte("dummy"), 0o600); err != nil {
		t.Fatalf("write dummy archive: %v", err)
	}

	mgr := NewCoreManager(t.TempDir(), "", "")
	if err := mgr.verifyXrayDigest(context.Background(), srv.URL+"/missing.dgst", archive, "", false); err == nil {
		t.Fatalf("expected verifyXrayDigest to fail closed on HTTP 404")
	}
	if err := mgr.verifyXrayDigest(context.Background(), srv.URL+"/badformat.dgst", archive, "", false); err == nil {
		t.Fatalf("expected verifyXrayDigest to fail closed on malformed .dgst")
	}
}

func TestParseBinaryVersionOutput(t *testing.T) {
	if got := parseBinaryVersionOutput("Xray 26.11.9 (Xray, Penetrates Everything.)\r\nCustom", EngineXray); got != "26.11.9" {
		t.Fatalf("expected Xray version 26.11.9, got %q", got)
	}
	if got := parseBinaryVersionOutput("sing-box version 1.11.4\nEnvironment: go1.24", EngineSingBox); got != "1.11.4" {
		t.Fatalf("expected sing-box version 1.11.4, got %q", got)
	}
	if got := parseBinaryVersionOutput("  \r\n ", EngineXray); got != "" {
		t.Fatalf("expected empty version for blank output, got %q", got)
	}
}

func TestSmokeCheckBinaryVersionRetriesTransientFailure(t *testing.T) {
	var attempts int
	ver, err := smokeCheckBinaryVersionWith(
		context.Background(),
		"xray.exe",
		EngineXray,
		3,
		time.Second,
		[]time.Duration{0, 0},
		func(_ context.Context, _ string, _ string, _ time.Duration) (string, error) {
			attempts++
			if attempts < 3 {
				return "", fmt.Errorf("timed out after 15s: signal: killed")
			}
			return "26.11.9", nil
		},
	)
	if err != nil {
		t.Fatalf("expected smoke check to succeed on retry, got err=%v", err)
	}
	if attempts != 3 || ver != "26.11.9" {
		t.Fatalf("expected 3 attempts and version 26.11.9, got attempts=%d ver=%q", attempts, ver)
	}
}

func TestSmokeCheckBinaryVersionReturnsUnderlyingError(t *testing.T) {
	wantErr := errors.New("sharing violation")
	var attempts int
	_, err := smokeCheckBinaryVersionWith(
		context.Background(),
		"xray.exe",
		EngineXray,
		3,
		time.Second,
		[]time.Duration{0, 0},
		func(_ context.Context, _ string, _ string, _ time.Duration) (string, error) {
			attempts++
			return "", wantErr
		},
	)
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected underlying error %v, got %v", wantErr, err)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
}

func TestSmokeCheckBinaryVersionRespectsContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var attempts int
	_, err := smokeCheckBinaryVersionWith(
		ctx,
		"xray.exe",
		EngineXray,
		3,
		time.Second,
		[]time.Duration{5 * time.Second},
		func(_ context.Context, _ string, _ string, _ time.Duration) (string, error) {
			attempts++
			cancel()
			return "", errors.New("interrupted")
		},
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if attempts != 1 {
		t.Fatalf("expected immediate stop on cancel after 1 attempt, got %d", attempts)
	}
}

func TestSmokeCheckBinaryVersionFailsFastOnDeterministicError(t *testing.T) {
	wantErr := errors.New("exec format error")
	var attempts int
	_, err := smokeCheckBinaryVersionWith(
		context.Background(),
		"xray.exe",
		EngineXray,
		3,
		time.Second,
		[]time.Duration{time.Second},
		func(_ context.Context, _ string, _ string, _ time.Duration) (string, error) {
			attempts++
			return "", wantErr
		},
	)
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected deterministic error %v, got %v", wantErr, err)
	}
	if attempts != 1 {
		t.Fatalf("expected deterministic error to fail fast in 1 attempt, got %d", attempts)
	}
}

func TestFormatSmokeCheckErrorWindowsAntivirusHint(t *testing.T) {
	binDir := filepath.Join("C:", "MiHub", "bin")
	winErr := formatSmokeCheckError(EngineXray, binDir, "windows", fmt.Errorf("timed out after 15s: %w", context.DeadlineExceeded))
	if !strings.Contains(winErr.Error(), "Windows Defender") || !strings.Contains(winErr.Error(), binDir) {
		t.Fatalf("expected Windows AV whitelist hint with %q, got %q", binDir, winErr.Error())
	}

	linuxErr := formatSmokeCheckError(EngineXray, "/var/lib/mihub/bin", "linux", fmt.Errorf("timed out after 15s: %w", context.DeadlineExceeded))
	if strings.Contains(linuxErr.Error(), "Windows Defender") {
		t.Fatalf("did not expect Windows AV hint on linux, got %q", linuxErr.Error())
	}

	detErr := formatSmokeCheckError(EngineXray, binDir, "windows", errors.New("exec format error"))
	if strings.Contains(detErr.Error(), "Windows Defender") {
		t.Fatalf("did not expect Windows AV hint on deterministic error, got %q", detErr.Error())
	}
}

func TestListInstalledVersionsIgnoresStagingDirs(t *testing.T) {
	dataDir := t.TempDir()
	mgr := NewCoreManager(dataDir, "", "")
	mgr.detectOpts.TargetGOOS = "linux"

	for _, relPath := range []string{
		filepath.Join("bin", EngineXray, ".staging-abc", "xray"),
		filepath.Join("bin", EngineXray, "v25.3.6", "xray"),
	} {
		p := filepath.Join(dataDir, relPath)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, []byte("fake"), 0o755); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	if isSafeVersionName(".staging-abc") {
		t.Fatalf("expected .staging-abc to be rejected by isSafeVersionName")
	}
	mgr.mu.RLock()
	versions := mgr.listInstalledVersionsLocked(EngineXray)
	mgr.mu.RUnlock()
	if len(versions) != 1 || versions[0] != "v25.3.6" {
		t.Fatalf("expected only [v25.3.6], got %+v", versions)
	}
}

func TestVerifySingboxDigest(t *testing.T) {
	payload := []byte("fake-singbox-archive")
	sum := sha256.Sum256(payload)
	validHex := hex.EncodeToString(sum[:])

	archive := filepath.Join(t.TempDir(), "sing-box-1.11.0-windows-amd64.zip")
	if err := os.WriteFile(archive, payload, 0o600); err != nil {
		t.Fatalf("write archive: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/repos/SagerNet/sing-box/releases/tags/v1.11.0":
			_, _ = fmt.Fprintf(w, `{"tag_name":"v1.11.0","assets":[{"name":"sing-box-1.11.0-windows-amd64.zip","browser_download_url":"https://example.com/ok.zip","digest":"sha256:%s"}]}`, validHex)
		case "/repos/SagerNet/sing-box/releases/tags/v1.11.1":
			_, _ = fmt.Fprintf(w, `{"tag_name":"v1.11.1","assets":[{"name":"sing-box-1.11.1-windows-amd64.zip","browser_download_url":"https://example.com/bad.zip","digest":"sha256:%s"}]}`, strings.Repeat("0", 64))
		case "/repos/SagerNet/sing-box/releases/tags/v1.10.0":
			_, _ = w.Write([]byte(`{"tag_name":"v1.10.0","assets":[{"name":"sing-box-1.10.0-windows-amd64.zip","browser_download_url":"https://example.com/nodigest.zip"}]}`))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	mgr := NewCoreManager(t.TempDir(), "", "")
	mgr.apiBaseURL = srv.URL

	if err := mgr.verifySingboxDigest(context.Background(), "SagerNet/sing-box", "v1.11.0", "sing-box-1.11.0-windows-amd64.zip", archive, ""); err != nil {
		t.Fatalf("expected matching sing-box digest to pass, got %v", err)
	}
	if err := mgr.verifySingboxDigest(context.Background(), "SagerNet/sing-box", "v1.11.1", "sing-box-1.11.1-windows-amd64.zip", archive, ""); err == nil {
		t.Fatalf("expected mismatched sing-box digest to fail")
	}
	if err := mgr.verifySingboxDigest(context.Background(), "SagerNet/sing-box", "v1.10.0", "sing-box-1.10.0-windows-amd64.zip", archive, ""); err != nil {
		t.Fatalf("expected missing digest metadata to skip cleanly, got %v", err)
	}
	if err := mgr.verifySingboxDigest(context.Background(), "SagerNet/sing-box", "v1.12.0", "sing-box-1.12.0-windows-amd64.zip", archive, ""); err != nil {
		t.Fatalf("expected API HTTP 403 fallback to skip cleanly, got %v", err)
	}
}

func TestInstallStagedBinaryZeroCopyRename(t *testing.T) {
	base := filepath.Join(t.TempDir(), "bin", EngineXray)
	staging := filepath.Join(base, ".staging-123")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		t.Fatalf("mkdir staging: %v", err)
	}
	src := filepath.Join(staging, "xray.exe")
	if err := os.WriteFile(src, []byte("xray-binary-content"), 0o644); err != nil {
		t.Fatalf("write staged binary: %v", err)
	}

	dst := filepath.Join(base, "v26.11.9", "xray.exe")
	if err := installStagedBinary(src, dst, "windows"); err != nil {
		t.Fatalf("installStagedBinary failed: %v", err)
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected staged source %s to be moved, stat err=%v", src, err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read installed binary: %v", err)
	}
	if string(got) != "xray-binary-content" {
		t.Fatalf("unexpected installed content: %q", string(got))
	}
}
