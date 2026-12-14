package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/wkwbk/MiHub/internal/releaseutil"
)

func TestWorkerBinaryAssetName(t *testing.T) {
	cases := []struct {
		goos, goarch string
		want         string
		wantErr      bool
	}{
		{"linux", "amd64", "mihub-worker-linux-amd64", false},
		{"linux", "arm64", "mihub-worker-linux-arm64", false},
		{"windows", "amd64", "mihub-worker-windows-amd64.exe", false},
		{"darwin", "amd64", "", true},
	}
	for _, tc := range cases {
		got, err := releaseutil.WorkerBinaryAssetName(tc.goos, tc.goarch)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("expected error for %s/%s", tc.goos, tc.goarch)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("workerBinaryAssetName(%s,%s) = %q (%v), want %q", tc.goos, tc.goarch, got, err, tc.want)
		}
	}
}

func TestParseChecksumAndVerifySHA256(t *testing.T) {
	sample := "deadbeef  other-file\n"
	content := []byte("mihub-worker-binary-payload")
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])

	sample += hexSum + "  dist/mihub-worker-linux-amd64\n"
	got, err := releaseutil.ParseChecksumsTxt(sample, "mihub-worker-linux-amd64")
	if err != nil || got != hexSum {
		t.Fatalf("ParseChecksumsTxt = (%q, %v), want %q", got, err, hexSum)
	}
	if missing, err := releaseutil.ParseChecksumsTxt(sample, "missing-bin"); err == nil {
		t.Fatalf("expected error for missing asset, got %q", missing)
	}

	tmp := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	if err := releaseutil.VerifyFileSHA256(tmp, hexSum); err != nil {
		t.Fatalf("VerifyFileSHA256 valid failed: %v", err)
	}
	if err := releaseutil.VerifyFileSHA256(tmp, "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Fatal("expected error on SHA256 mismatch")
	}
}

func TestSelectWorkerReleaseSkipsDraftAndPrerelease(t *testing.T) {
	releases := []ghReleaseEntry{
		{
			TagName:    "v2.0.0-rc.1",
			Prerelease: true,
			Assets: []ghReleaseAsset{
				{Name: "mihub-worker-linux-amd64", BrowserDownloadURL: "https://example.com/rc"},
				{Name: "checksums.txt", BrowserDownloadURL: "https://example.com/rc-sum"},
			},
		},
		{
			TagName: "v1.9.0",
			Draft:   true,
			Assets: []ghReleaseAsset{
				{Name: "mihub-worker-linux-amd64", BrowserDownloadURL: "https://example.com/draft"},
				{Name: "checksums.txt", BrowserDownloadURL: "https://example.com/draft-sum"},
			},
		},
		{
			TagName: "v1.2.0",
			Assets: []ghReleaseAsset{
				{Name: "mihub-worker-linux-amd64", BrowserDownloadURL: "https://example.com/stable"},
				{Name: "checksums.txt", BrowserDownloadURL: "https://example.com/stable-sum"},
			},
		},
	}

	tag, binURL, sumURL, ok := selectWorkerRelease(releases, "mihub-worker-linux-amd64")
	if !ok || tag != "v1.2.0" || binURL != "https://example.com/stable" || sumURL != "https://example.com/stable-sum" {
		t.Fatalf("selectWorkerRelease selected unexpected release: ok=%v tag=%q bin=%q sum=%q", ok, tag, binURL, sumURL)
	}
}

func TestReplaceExecutableFileWindowsRollbackOnMissingTmp(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "mihub-worker.exe")
	if err := os.WriteFile(exePath, []byte("original-binary"), 0o755); err != nil {
		t.Fatalf("write exe: %v", err)
	}
	missingTmp := filepath.Join(dir, "does-not-exist.new")
	if err := releaseutil.ReplaceExecutableFile(missingTmp, exePath, "windows"); err == nil {
		t.Fatal("expected error when staged tmp file is missing")
	}
	got, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("expected original executable to be rolled back, read error: %v", err)
	}
	if string(got) != "original-binary" {
		t.Fatalf("unexpected executable content after rollback: %q", string(got))
	}
}
