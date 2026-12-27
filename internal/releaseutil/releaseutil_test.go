package releaseutil

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func shaHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestRepoAndAssetHelpers(t *testing.T) {
	if got := ApplyGitHubProxyPrefix("https://github.com/a/b", ""); got != "https://github.com/a/b" {
		t.Fatalf("empty proxy changed URL: %q", got)
	}
	if got := ApplyGitHubProxyPrefix("https://github.com/a/b", " https://mirror.example "); got != "https://mirror.example/https://github.com/a/b" {
		t.Fatalf("ApplyGitHubProxyPrefix = %q", got)
	}
	if got := ApplyGitHubProxyPrefix("https://github.com/a/b", "https://mirror.example/"); got != "https://mirror.example/https://github.com/a/b" {
		t.Fatalf("ApplyGitHubProxyPrefix with slash = %q", got)
	}

	if !VersionsMatch("v1.2.3", "1.2.3") || VersionsMatch("v1.2.3-dev", "v1.2.3-dev") || VersionsMatch("", "v1.2.3") {
		t.Fatal("VersionsMatch contract mismatch")
	}

	if a, err := WorkerBinaryAssetName("linux", "amd64"); err != nil || a != "mihub-worker-linux-amd64" {
		t.Fatalf("WorkerBinaryAssetName = %q, %v", a, err)
	}
	if _, err := WorkerBinaryAssetName("darwin", "amd64"); err == nil {
		t.Fatal("expected unsupported worker platform error")
	}

	if a, err := XrayZipAssetName("linux", "arm64"); err != nil || a != "Xray-linux-arm64-v8a.zip" {
		t.Fatalf("XrayZipAssetName = %q, %v", a, err)
	}
	if _, err := XrayZipAssetName("freebsd", "amd64"); err == nil {
		t.Fatal("expected unsupported xray platform error")
	}

	if a, isZip, err := SingboxReleaseAssetName("v1.11.0", "linux", "amd64", SingboxAssetOptions{UseMusl: false}); err != nil || isZip || a != "sing-box-1.11.0-linux-amd64.tar.gz" {
		t.Fatalf("SingboxReleaseAssetName glibc = %q, %v, %v", a, isZip, err)
	}
	if a, isZip, err := SingboxReleaseAssetName("v1.11.0", "linux", "arm64", SingboxAssetOptions{UseMusl: true}); err != nil || isZip || a != "sing-box-1.11.0-linux-arm64-musl.tar.gz" {
		t.Fatalf("SingboxReleaseAssetName musl = %q, %v, %v", a, isZip, err)
	}
	if a, isZip, err := SingboxReleaseAssetName("1.11.0", "windows", "amd64", SingboxAssetOptions{}); err != nil || !isZip || a != "sing-box-1.11.0-windows-amd64.zip" {
		t.Fatalf("SingboxReleaseAssetName windows = %q, %v, %v", a, isZip, err)
	}
}

func TestChecksumAndDgstVerification(t *testing.T) {
	payload := []byte("release-payload")
	sum := shaHex(payload)
	badHex := strings.Repeat("z", 64)
	checksums := fmt.Sprintf("%s  dist\\mihub-worker-windows-amd64.exe\n%s  dist/mihub-worker-linux-amd64\n",
		badHex, strings.ToUpper(sum))

	if _, err := ParseChecksumsTxt(checksums, "mihub-worker-windows-amd64.exe"); err == nil {
		t.Fatal("expected invalid non-hex 64-char hash to be rejected")
	}
	got, err := ParseChecksumsTxt(checksums, "mihub-worker-linux-amd64")
	if err != nil || got != sum {
		t.Fatalf("ParseChecksumsTxt = %q, %v (want %q)", got, err, sum)
	}

	// Xray dgst formats: equals with space, equals without space, invalid length.
	for _, sample := range []string{
		"MD5= 1234\nSHA2-256= " + strings.ToUpper(sum) + "\n",
		"SHA256=" + sum + "\n",
		"SHA2-256= " + sum + "  Xray-linux-64.zip\n",
	} {
		parsed, err := ParseDgstSHA256(sample)
		if err != nil || parsed != sum {
			t.Fatalf("ParseDgstSHA256(%q) = %q, %v", sample, parsed, err)
		}
	}
	if _, err := ParseDgstSHA256("SHA2-256= not-hex\n"); err == nil {
		t.Fatal("expected invalid .dgst digest error")
	}

	tmp := filepath.Join(t.TempDir(), "payload.bin")
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyFileSHA256(tmp, strings.ToUpper(sum)); err != nil {
		t.Fatalf("VerifyFileSHA256 valid failed: %v", err)
	}
	if err := VerifyFileSHA256(tmp, strings.Repeat("0", 64)); err == nil {
		t.Fatal("expected mismatch error")
	}
	if err := VerifyFileSHA256(tmp, "short"); err == nil {
		t.Fatal("expected malformed hash error")
	}
}

func TestArchiveExtractionAndSizeLimit(t *testing.T) {
	tmp := t.TempDir()

	// Zip extraction (with mixed case + backslash path + size limit check).
	zipPath := filepath.Join(tmp, "bundle.zip")
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for name, content := range map[string]string{
		`nested\Xray`: "xray-binary",
		"geoip.dat":   "geoip-data",
		"geosite.dat": "geosite-data",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath, zipBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	xrayBin := filepath.Join(tmp, "bin", "xray")
	assetDir := filepath.Join(tmp, "assets")
	if err := ExtractXrayZip(zipPath, xrayBin, assetDir, true); err != nil {
		t.Fatalf("ExtractXrayZip failed: %v", err)
	}
	if b, err := os.ReadFile(xrayBin); err != nil || string(b) != "xray-binary" {
		t.Fatalf("xray mismatch: %q, %v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(assetDir, "geoip.dat")); err != nil || string(b) != "geoip-data" {
		t.Fatalf("geoip.dat mismatch: %q, %v", string(b), err)
	}

	// Oversized zip entry must fail maxFileBytes limit.
	limitDst := filepath.Join(tmp, "too-big-xray")
	if err := ExtractFileFromZip(zipPath, "xray", limitDst, 0o755, 4); err == nil || !strings.Contains(err.Error(), "exceeds max allowed size") {
		t.Fatalf("expected zip limit error, got %v", err)
	}
	if _, err := os.Stat(limitDst); !os.IsNotExist(err) {
		t.Fatal("expected oversized output file to be removed")
	}

	// Tar.gz extraction supporting tar.TypeRegA and size limit check.
	tarGzPath := filepath.Join(tmp, "singbox.tar.gz")
	var tarBuf bytes.Buffer
	gw := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gw)
	sbContent := []byte("sing-box-bin")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "sing-box-1.11.0-linux-amd64/sing-box",
		Mode:     0o755,
		Size:     int64(len(sbContent)),
		Typeflag: tar.TypeRegA,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(sbContent); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gw.Close()
	if err := os.WriteFile(tarGzPath, tarBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	sbBin := filepath.Join(tmp, "bin", "sing-box")
	if err := ExtractFileFromTarGzAtomic(tarGzPath, "sing-box", sbBin, 0o755, 0); err != nil {
		t.Fatalf("ExtractFileFromTarGzAtomic failed: %v", err)
	}
	if b, err := os.ReadFile(sbBin); err != nil || string(b) != "sing-box-bin" {
		t.Fatalf("sing-box mismatch: %q, %v", string(b), err)
	}
	sbTooBig := filepath.Join(tmp, "bin", "sing-box-big")
	if err := ExtractFileFromTarGz(tarGzPath, "sing-box", sbTooBig, 0o755, 4); err == nil || !strings.Contains(err.Error(), "exceeds max allowed size") {
		t.Fatalf("expected tar.gz limit error, got %v", err)
	}

	// Zip symlink entries must be skipped so they cannot shadow real binaries.
	symZipPath := filepath.Join(tmp, "symlink-shadow.zip")
	var symZipBuf bytes.Buffer
	szw := zip.NewWriter(&symZipBuf)
	symHdr := &zip.FileHeader{
		Name:   "xray",
		Method: zip.Store,
	}
	symHdr.SetMode(os.ModeSymlink | 0o777)
	sw, err := szw.CreateHeader(symHdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = sw.Write([]byte("/etc/passwd"))
	rw, err := szw.Create("nested/xray")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = rw.Write([]byte("real-xray-binary"))
	if err := szw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(symZipPath, symZipBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	symSingleDst := filepath.Join(tmp, "bin", "xray-nosym")
	if err := os.MkdirAll(filepath.Dir(symSingleDst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ExtractFileFromZip(symZipPath, "xray", symSingleDst, 0o755, 0); err != nil {
		t.Fatalf("ExtractFileFromZip with leading symlink failed: %v", err)
	}
	if b, err := os.ReadFile(symSingleDst); err != nil || string(b) != "real-xray-binary" {
		t.Fatalf("expected real-xray-binary from ExtractFileFromZip, got %q (%v)", string(b), err)
	}

	symDir := filepath.Join(tmp, "sym-dir")
	if err := os.MkdirAll(symDir, 0o755); err != nil {
		t.Fatal(err)
	}
	extractedMap, err := ExtractFilesFromZipToDir(symZipPath, symDir, []string{"xray"}, 0)
	if err != nil {
		t.Fatalf("ExtractFilesFromZipToDir with leading symlink failed: %v", err)
	}
	if b, err := os.ReadFile(extractedMap["xray"]); err != nil || string(b) != "real-xray-binary" {
		t.Fatalf("expected real-xray-binary from ExtractFilesFromZipToDir, got %q (%v)", string(b), err)
	}
}

func TestMihomoReleaseAssetAndExtractors(t *testing.T) {
	cases := []struct {
		goos, goarch string
		wantAsset    string
		wantKind     string
	}{
		{"linux", "amd64", "mihomo-linux-amd64-compatible-v1.19.10.gz", "gz"},
		{"linux", "arm64", "mihomo-linux-arm64-v1.19.10.gz", "gz"},
		{"windows", "amd64", "mihomo-windows-amd64-compatible-v1.19.10.zip", "zip"},
		{"windows", "arm64", "mihomo-windows-arm64-v1.19.10.zip", "zip"},
		{"darwin", "amd64", "mihomo-darwin-amd64-compatible-v1.19.10.gz", "gz"},
		{"darwin", "arm64", "mihomo-darwin-arm64-v1.19.10.gz", "gz"},
	}
	for _, tc := range cases {
		asset, kind, err := MihomoReleaseAssetName("1.19.10", tc.goos, tc.goarch)
		if err != nil {
			t.Fatalf("%s/%s unexpected err: %v", tc.goos, tc.goarch, err)
		}
		if asset != tc.wantAsset || kind != tc.wantKind {
			t.Fatalf("%s/%s got (%q, %q), want (%q, %q)", tc.goos, tc.goarch, asset, kind, tc.wantAsset, tc.wantKind)
		}
	}
	if _, _, err := MihomoReleaseAssetName("v1.19.10", "freebsd", "amd64"); err == nil {
		t.Fatal("expected unsupported platform error for freebsd/amd64")
	}

	tmp := t.TempDir()
	// Single-file gzip archive (Linux/macOS mihomo asset)
	gzPath := filepath.Join(tmp, "mihomo.gz")
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write([]byte("fake-mihomo-linux-bin")); err != nil {
		t.Fatal(err)
	}
	_ = gw.Close()
	if err := os.WriteFile(gzPath, gzBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	gzDst := filepath.Join(tmp, "mihomo")
	if err := ExtractSingleGzipFile(gzPath, gzDst, 0o755, 0); err != nil {
		t.Fatalf("ExtractSingleGzipFile: %v", err)
	}
	if got, err := os.ReadFile(gzDst); err != nil || string(got) != "fake-mihomo-linux-bin" {
		t.Fatalf("ExtractSingleGzipFile content mismatch: %q, %v", string(got), err)
	}

	// Windows zip archive with variant exe name (mihomo-windows-amd64-compatible.exe)
	zipPath := filepath.Join(tmp, "mihomo.zip")
	var zBuf bytes.Buffer
	zw := zip.NewWriter(&zBuf)
	w, err := zw.Create("mihomo-windows-amd64-compatible.exe")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("fake-mihomo-win-bin"))
	_ = zw.Close()
	if err := os.WriteFile(zipPath, zBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	zipDst := filepath.Join(tmp, "mihomo.exe")
	if err := ExtractMatchingFileFromZip(zipPath, zipDst, 0o755, 0, func(base string) bool {
		lower := strings.ToLower(base)
		return strings.EqualFold(base, "mihomo.exe") ||
			(strings.HasPrefix(lower, "mihomo") && strings.HasSuffix(lower, ".exe"))
	}); err != nil {
		t.Fatalf("ExtractMatchingFileFromZip: %v", err)
	}
	if got, err := os.ReadFile(zipDst); err != nil || string(got) != "fake-mihomo-win-bin" {
		t.Fatalf("ExtractMatchingFileFromZip content mismatch: %q, %v", string(got), err)
	}
}

func TestAtomicInstallAndWindowsReplaceRollback(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.bin")
	dst := filepath.Join(tmp, "sub", "dst.bin")
	if err := os.WriteFile(src, []byte("atomic-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AtomicInstallFile(src, dst, 0o755); err != nil {
		t.Fatalf("AtomicInstallFile failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "atomic-content" {
		t.Fatalf("dst mismatch: %q, %v", string(got), err)
	}

	exePath := filepath.Join(tmp, "worker.exe")
	if err := os.WriteFile(exePath, []byte("orig"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceExecutableFile(filepath.Join(tmp, "missing.new"), exePath, "windows"); err == nil {
		t.Fatal("expected error when tmp missing")
	}
	rolled, err := os.ReadFile(exePath)
	if err != nil || string(rolled) != "orig" {
		t.Fatalf("expected rollback to restore orig, got %q (%v)", string(rolled), err)
	}
}

func TestHTTPHelpersAndSingboxResolution(t *testing.T) {
	var hits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/flaky":
			if hits.Add(1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte("recovered"))
		case "/big":
			_, _ = w.Write([]byte("0123456789abcdef"))
		case "/https://github.com/SagerNet/sing-box/releases/latest":
			http.Redirect(w, r, srv.URL+"/SagerNet/sing-box/releases/tag/v1.12.0", http.StatusFound)
		case "/SagerNet/sing-box/releases/tag/v1.12.0":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	body, err := GetBytes(context.Background(), srv.Client(), srv.URL+"/flaky", nil, 2, 1024)
	if err != nil || string(body) != "recovered" {
		t.Fatalf("GetBytes retry failed: %q, %v", string(body), err)
	}

	// Cancellation during retry backoff aborts promptly.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	if _, err := GetBytes(ctx, srv.Client(), srv.URL+"/missing", nil, 3, 1024); err == nil {
		t.Fatal("expected canceled error")
	}

	// Download size cap enforcement and atomic overwrite with no leftover temp files.
	dlDir := t.TempDir()
	dlDst := filepath.Join(dlDir, "dl.bin")
	if err := os.WriteFile(dlDst, []byte("original-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DownloadFile(context.Background(), srv.Client(), srv.URL+"/big", dlDst, nil, 1, 5); err == nil {
		t.Fatal("expected download maxBytes error")
	}
	if got, err := os.ReadFile(dlDst); err != nil || string(got) != "original-content" {
		t.Fatalf("failed DownloadFile should preserve existing file, got %q (%v)", string(got), err)
	}
	if err := DownloadFile(context.Background(), srv.Client(), srv.URL+"/big", dlDst, nil, 1, 1024); err != nil {
		t.Fatalf("DownloadFile overwrite failed: %v", err)
	}
	if got, err := os.ReadFile(dlDst); err != nil || string(got) != "0123456789abcdef" {
		t.Fatalf("DownloadFile overwrite mismatch: %q (%v)", string(got), err)
	}
	entries, err := os.ReadDir(dlDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "dl.bin" {
		t.Fatalf("expected only dl.bin without leftover temp files, got %v", entries)
	}

	// API proxy miss falls back to 302 redirect tag resolution.
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "api.github.com" {
				return nil, fmt.Errorf("offline")
			}
			return http.DefaultTransport.RoundTrip(req)
		}),
	}
	url, err := ResolveLatestSingboxLinuxTarURL(context.Background(), client, "arm64", srv.URL, "test-ua")
	if err != nil {
		t.Fatalf("ResolveLatestSingboxLinuxTarURL failed: %v", err)
	}
	want := "https://github.com/SagerNet/sing-box/releases/download/v1.12.0/sing-box-1.12.0-linux-arm64.tar.gz"
	if url != want {
		t.Fatalf("got %q, want %q", url, want)
	}

	// API release resolution returns asset name, URL, SHA-256 digest, and zip flag for latest & tagged releases.
	digestHex := shaHex([]byte("singbox-archive"))
	relSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/https://api.github.com/repos/SagerNet/sing-box/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v1.14.7","assets":[{"name":"sing-box-1.14.7-linux-amd64-musl.tar.gz","browser_download_url":"https://example.com/musl.tar.gz","digest":"sha256:%s"},{"name":"sing-box-1.14.7-linux-amd64.tar.gz","browser_download_url":"https://example.com/glibc.tar.gz","digest":"sha256:%s"}]}`,
				strings.Repeat("0", 64), digestHex)
		case "/https://api.github.com/repos/SagerNet/sing-box/releases/tags/v1.14.7":
			fmt.Fprintf(w, `{"tag_name":"v1.14.7","assets":[{"name":"sing-box-1.14.7-windows-amd64.zip","browser_download_url":"https://example.com/win.zip","digest":"sha256:%s"}]}`,
				digestHex)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer relSrv.Close()

	assetName, dlURL, gotSHA, err := ResolveLatestSingboxLinuxTar(context.Background(), client, "amd64", relSrv.URL, "test-ua")
	if err != nil {
		t.Fatalf("ResolveLatestSingboxLinuxTar failed: %v", err)
	}
	if assetName != "sing-box-1.14.7-linux-amd64.tar.gz" || dlURL != "https://example.com/glibc.tar.gz" || gotSHA != digestHex {
		t.Fatalf("ResolveLatestSingboxLinuxTar = (%q, %q, %q)", assetName, dlURL, gotSHA)
	}

	tagAsset, tagURL, tagSHA, isZip, err := ResolveSingboxReleaseByTag(context.Background(), client, "1.14.7", "windows", "amd64", relSrv.URL, "test-ua")
	if err != nil {
		t.Fatalf("ResolveSingboxReleaseByTag failed: %v", err)
	}
	if tagAsset != "sing-box-1.14.7-windows-amd64.zip" || tagURL != "https://example.com/win.zip" || tagSHA != digestHex || !isZip {
		t.Fatalf("ResolveSingboxReleaseByTag = (%q, %q, %q, %v)", tagAsset, tagURL, tagSHA, isZip)
	}
}

func TestGitHubReleaseAssetSelectionAndDigest(t *testing.T) {
	validHex := strings.Repeat("a", 64)
	if got := ParseGitHubAssetDigest("sha256:" + strings.ToUpper(validHex)); got != validHex {
		t.Fatalf("ParseGitHubAssetDigest got %q, want %q", got, validHex)
	}
	if got := ParseGitHubAssetDigest("sha256:short"); got != "" {
		t.Fatalf("ParseGitHubAssetDigest short should be empty, got %q", got)
	}

	sbRel := &GitHubRelease{
		TagName: "v1.12.0",
		Assets: []GitHubReleaseAsset{
			{Name: "sing-box-1.12.0-linux-amd64-musl.tar.gz", BrowserDownloadURL: "https://example.com/musl.tar.gz"},
			{Name: "sing-box-1.12.0-linux-amd64.tar.gz", BrowserDownloadURL: "https://example.com/glibc.tar.gz", Digest: "sha256:" + validHex},
		},
	}
	name, dlURL, sha, ok := SelectSingboxReleaseAsset(sbRel, "linux-amd64.tar.gz")
	if !ok || name != "sing-box-1.12.0-linux-amd64.tar.gz" || dlURL != "https://example.com/glibc.tar.gz" || sha != validHex {
		t.Fatalf("SelectSingboxReleaseAsset unexpected: ok=%v name=%q url=%q sha=%q", ok, name, dlURL, sha)
	}

	xrRel := &GitHubRelease{
		TagName: "v25.1.1",
		Assets: []GitHubReleaseAsset{
			{Name: "Xray-linux-64.zip", BrowserDownloadURL: "https://example.com/Xray-linux-64.zip", Digest: "sha256:" + validHex},
			{Name: "Xray-linux-64.zip.dgst", BrowserDownloadURL: "https://example.com/Xray-linux-64.zip.dgst"},
		},
	}
	xrDL, xrDgst, xrSHA := SelectXrayReleaseAssets(xrRel, "Xray-linux-64.zip")
	if xrDL != "https://example.com/Xray-linux-64.zip" || xrDgst != "https://example.com/Xray-linux-64.zip.dgst" || xrSHA != validHex {
		t.Fatalf("SelectXrayReleaseAssets unexpected: dl=%q dgst=%q sha=%q", xrDL, xrDgst, xrSHA)
	}
}

func TestGetBytesAndDownloadFileAbortOn404AndSizeLimit(t *testing.T) {
	ctx := context.Background()
	var hits404 atomic.Int32
	var hitsOversize atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/404":
			hits404.Add(1)
			http.NotFound(w, r)
		case "/big":
			hitsOversize.Add(1)
			_, _ = w.Write([]byte("0123456789ABCDEF"))
		default:
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer srv.Close()

	if _, err := GetBytes(ctx, srv.Client(), srv.URL+"/404", nil, 3, 1024); err == nil {
		t.Fatal("expected 404 error from GetBytes")
	}
	if hits404.Load() != 1 {
		t.Fatalf("expected GetBytes to abort 404 on attempt 1, got %d hits", hits404.Load())
	}

	if _, err := GetBytes(ctx, srv.Client(), srv.URL+"/big", nil, 3, 8); err == nil || !strings.Contains(err.Error(), "exceeds max allowed size") {
		t.Fatalf("expected size limit error from GetBytes, got %v", err)
	}
	if hitsOversize.Load() != 1 {
		t.Fatalf("expected GetBytes to abort oversize on attempt 1, got %d hits", hitsOversize.Load())
	}

	hits404.Store(0)
	hitsOversize.Store(0)
	dst := filepath.Join(t.TempDir(), "out.bin")
	if err := DownloadFile(ctx, srv.Client(), srv.URL+"/404", dst, nil, 3, 1024); err == nil {
		t.Fatal("expected 404 error from DownloadFile")
	}
	if hits404.Load() != 1 {
		t.Fatalf("expected DownloadFile to abort 404 on attempt 1, got %d hits", hits404.Load())
	}

	if err := DownloadFile(ctx, srv.Client(), srv.URL+"/big", dst, nil, 3, 8); err == nil || !strings.Contains(err.Error(), "exceeds max allowed size") {
		t.Fatalf("expected size limit error from DownloadFile, got %v", err)
	}
	if hitsOversize.Load() != 1 {
		t.Fatalf("expected DownloadFile to abort oversize on attempt 1, got %d hits", hitsOversize.Load())
	}
}
