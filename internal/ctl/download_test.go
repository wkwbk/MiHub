package ctl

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
	"testing"

	"github.com/wkwbk/MiHub/internal/releaseutil"
)

func shaHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestParseChecksumAndVerifySHA256(t *testing.T) {
	payload := []byte("mihub-master-binary-bytes")
	sum := shaHex(payload)
	checksums := fmt.Sprintf("%s  dist/mihub-master-linux-amd64\n%s *mihub-worker-linux-amd64\n",
		strings.ToUpper(sum), strings.Repeat("a", 64))

	got, err := releaseutil.ParseChecksumsTxt(checksums, "mihub-master-linux-amd64")
	if err != nil {
		t.Fatalf("ParseChecksumsTxt failed: %v", err)
	}
	if got != sum {
		t.Fatalf("ParseChecksumsTxt = %q, want %q", got, sum)
	}
	if _, err := releaseutil.ParseChecksumsTxt(checksums, "missing-asset"); err == nil {
		t.Fatal("expected error for missing asset")
	}

	tmp := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := releaseutil.VerifyFileSHA256(tmp, sum); err != nil {
		t.Fatalf("VerifyFileSHA256 failed: %v", err)
	}

	if err := os.WriteFile(tmp, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := releaseutil.VerifyFileSHA256(tmp, sum); err == nil {
		t.Fatal("expected VerifyFileSHA256 to reject tampered file")
	}
}

func TestDownloadAndVerifyWithHTTPTestServer(t *testing.T) {
	payload := []byte("#!/bin/sh\necho ok\n")
	sum := shaHex(payload)
	serveTampered := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/mihub-master-linux-amd64"):
			if serveTampered {
				_, _ = w.Write([]byte("evil-binary"))
				return
			}
			_, _ = w.Write(payload)
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			fmt.Fprintf(w, "%s  mihub-master-linux-amd64\n", sum)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	cfg := DefaultConfig()
	cfg.GitHubProxy = srv.URL
	cfg.MasterBin = filepath.Join(tmp, "bin", "mihub-master")

	var out, errOut bytes.Buffer
	noColor := false
	app := NewApp(Options{
		Cfg:          cfg,
		Out:          &out,
		ErrOut:       &errOut,
		HTTPClient:   srv.Client(),
		ColorEnabled: &noColor,
	})

	if err := app.DownloadAndVerify(context.Background(), "v1.2.3", "mihub-master-linux-amd64", cfg.MasterBin); err != nil {
		t.Fatalf("DownloadAndVerify failed: %v", err)
	}
	installed, err := os.ReadFile(cfg.MasterBin)
	if err != nil {
		t.Fatal(err)
	}
	if string(installed) != string(payload) {
		t.Fatalf("installed payload mismatch: %q", string(installed))
	}

	// Tampered download must fail and preserve existing binary.
	serveTampered = true
	if err := app.DownloadAndVerify(context.Background(), "v1.2.3", "mihub-master-linux-amd64", cfg.MasterBin); err == nil {
		t.Fatal("expected tampered download to fail SHA-256 verification")
	}
	after, _ := os.ReadFile(cfg.MasterBin)
	if string(after) != string(payload) {
		t.Fatal("existing binary was modified despite SHA-256 failure")
	}
}

func TestParseDgstAndExtractArchives(t *testing.T) {
	dgst := "MD5= 1234\nSHA2-256= " + strings.Repeat("b", 64) + "\n"
	sha, err := releaseutil.ParseDgstSHA256(dgst)
	if err != nil || sha != strings.Repeat("b", 64) {
		t.Fatalf("ParseDgstSHA256 = %q, %v", sha, err)
	}
	if _, err := releaseutil.ParseDgstSHA256("SHA1= deadbeef"); err == nil {
		t.Fatal("expected error when SHA2-256 missing")
	}

	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "xray.zip")
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for name, body := range map[string]string{
		"xray":        "xray-bin",
		"geoip.dat":   "geoip-bytes",
		"geosite.dat": "geosite-bytes",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zipPath, zipBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	xrayBin := filepath.Join(tmp, "out", "xray")
	assetDir := filepath.Join(tmp, "share", "xray")
	if err := releaseutil.ExtractXrayZip(zipPath, xrayBin, assetDir, true); err != nil {
		t.Fatalf("ExtractXrayZip failed: %v", err)
	}
	if b, err := os.ReadFile(xrayBin); err != nil || string(b) != "xray-bin" {
		t.Fatalf("xray binary mismatch: %q, %v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(assetDir, "geoip.dat")); err != nil || string(b) != "geoip-bytes" {
		t.Fatalf("geoip.dat mismatch: %q, %v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(assetDir, "geosite.dat")); err != nil || string(b) != "geosite-bytes" {
		t.Fatalf("geosite.dat mismatch: %q, %v", string(b), err)
	}

	// Test sing-box tar.gz extraction.
	tarGzPath := filepath.Join(tmp, "sing-box.tar.gz")
	var tarBuf bytes.Buffer
	gw := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gw)
	sbPayload := []byte("sing-box-bin")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "sing-box-1.10.0-linux-amd64/sing-box",
		Mode:     0o755,
		Size:     int64(len(sbPayload)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(sbPayload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gw.Close()
	if err := os.WriteFile(tarGzPath, tarBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	sbBin := filepath.Join(tmp, "out", "sing-box")
	if err := releaseutil.ExtractFileFromTarGzAtomic(tarGzPath, "sing-box", sbBin, 0o755, 0); err != nil {
		t.Fatalf("ExtractFileFromTarGzAtomic failed: %v", err)
	}
	if b, err := os.ReadFile(sbBin); err != nil || string(b) != "sing-box-bin" {
		t.Fatalf("sing-box binary mismatch: %q, %v", string(b), err)
	}
}

func TestVersionsMatchAndEnsureCLIWrapper(t *testing.T) {
	if !releaseutil.VersionsMatch("v1.2.3", "1.2.3") || !releaseutil.VersionsMatch("1.2.3", "v1.2.3") {
		t.Fatal("expected matching versions to return true")
	}
	if releaseutil.VersionsMatch("1.1.0-dev", "v1.1.0-dev") || releaseutil.VersionsMatch("", "v1.2.3") {
		t.Fatal("expected dev or empty versions to return false")
	}

	tmp := t.TempDir()
	cfg := DefaultConfig()
	cfg.CLIBin = filepath.Join(tmp, "bin", "mihub")
	cfg.CLIDir = filepath.Join(tmp, "etc", "mihub")
	cfg.MasterBin = filepath.Join(tmp, "bin", "mihub-master")

	noColor := false
	app := NewApp(Options{
		Cfg:          cfg,
		IsRoot:       func() bool { return true },
		ColorEnabled: &noColor,
	})
	if err := app.EnsureCLIWrapper(); err != nil {
		t.Fatalf("EnsureCLIWrapper failed: %v", err)
	}
	wrapBytes, err := os.ReadFile(cfg.CLIBin)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wrapBytes), cfg.MasterBin+" ctl \"$@\"") {
		t.Fatalf("unexpected wrapper contents:\n%s", string(wrapBytes))
	}
	if _, err := os.Stat(cfg.CLIEnvPath()); err != nil {
		t.Fatalf("expected cli.env created: %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestInstallSingboxVerifiesSHA256(t *testing.T) {
	var tarBuf bytes.Buffer
	gw := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gw)
	sbPayload := []byte("verified-sing-box-binary")
	if err := tw.WriteHeader(&tar.Header{
		Name:     "sing-box-1.14.7-linux-amd64/sing-box",
		Mode:     0o755,
		Size:     int64(len(sbPayload)),
		Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(sbPayload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gw.Close()
	validTar := tarBuf.Bytes()
	validSHA := shaHex(validTar)

	mode := "valid"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/https://api.github.com/repos/SagerNet/sing-box/releases/latest":
			digestField := fmt.Sprintf(`"digest":"sha256:%s"`, validSHA)
			if mode == "missing-digest" {
				digestField = `"digest":""`
			}
			fmt.Fprintf(w, `{"tag_name":"v1.14.7","assets":[{"name":"sing-box-1.14.7-linux-amd64.tar.gz","browser_download_url":"https://github.com/SagerNet/sing-box/releases/download/v1.14.7/sing-box-1.14.7-linux-amd64.tar.gz",%s}]}`, digestField)
		case "/https://github.com/SagerNet/sing-box/releases/download/v1.14.7/sing-box-1.14.7-linux-amd64.tar.gz":
			if mode == "tampered" {
				_, _ = w.Write([]byte("tampered-archive-payload"))
				return
			}
			_, _ = w.Write(validTar)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	offlineClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.URL.Host == "api.github.com" {
				return nil, fmt.Errorf("offline test blocks direct api.github.com")
			}
			return http.DefaultTransport.RoundTrip(req)
		}),
	}

	newApp := func(sbBin string) *App {
		cfg := DefaultConfig()
		cfg.GitHubProxy = srv.URL
		cfg.SingboxBin = sbBin
		var out, errOut bytes.Buffer
		noColor := false
		return NewApp(Options{
			Cfg:          cfg,
			Out:          &out,
			ErrOut:       &errOut,
			HTTPClient:   offlineClient,
			Runner:       &fakeRunner{available: map[string]bool{"sing-box": false}},
			ColorEnabled: &noColor,
		})
	}

	// 1. Missing digest in Release JSON must fail closed.
	mode = "missing-digest"
	missingBin := filepath.Join(t.TempDir(), "sing-box-missing")
	if err := newApp(missingBin).InstallSingbox(context.Background(), "amd64"); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected missing digest error, got %v", err)
	}
	if _, err := os.Stat(missingBin); !os.IsNotExist(err) {
		t.Fatal("missing-digest run must not install sing-box")
	}

	// 2. Tampered archive failing SHA-256 must fail and not install.
	mode = "tampered"
	tamperedBin := filepath.Join(t.TempDir(), "sing-box-tampered")
	if err := newApp(tamperedBin).InstallSingbox(context.Background(), "amd64"); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected SHA-256 verification error on tampered archive, got %v", err)
	}
	if _, err := os.Stat(tamperedBin); !os.IsNotExist(err) {
		t.Fatal("tampered run must not install sing-box")
	}

	// 3. Valid digest + valid archive installs cleanly.
	mode = "valid"
	validBin := filepath.Join(t.TempDir(), "sing-box-ok")
	if err := newApp(validBin).InstallSingbox(context.Background(), "amd64"); err != nil {
		t.Fatalf("expected InstallSingbox to succeed, got %v", err)
	}
	gotBytes, err := os.ReadFile(validBin)
	if err != nil || string(gotBytes) != string(sbPayload) {
		t.Fatalf("installed sing-box mismatch: %q, %v", string(gotBytes), err)
	}
}
