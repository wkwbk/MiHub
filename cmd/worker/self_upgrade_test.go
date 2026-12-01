package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkerBinaryAssetName(t *testing.T) {
	cases := []struct {
		goos, goarch string
		want         string
		wantErr      bool
	}{
		{"linux", "amd64", "misub-worker-linux-amd64", false},
		{"linux", "arm64", "misub-worker-linux-arm64", false},
		{"windows", "amd64", "misub-worker-windows-amd64.exe", false},
		{"darwin", "amd64", "", true},
	}
	for _, tc := range cases {
		got, err := workerBinaryAssetName(tc.goos, tc.goarch)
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
	content := []byte("misub-worker-binary-payload")
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])

	sample += hexSum + "  dist/misub-worker-linux-amd64\n"
	got := parseChecksumForAsset(sample, "misub-worker-linux-amd64")
	if got != hexSum {
		t.Fatalf("parseChecksumForAsset = %q, want %q", got, hexSum)
	}
	if missing := parseChecksumForAsset(sample, "missing-bin"); missing != "" {
		t.Fatalf("expected empty hash for missing asset, got %q", missing)
	}

	tmp := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		t.Fatalf("write temp: %v", err)
	}
	if err := verifyFileSHA256(tmp, hexSum); err != nil {
		t.Fatalf("verifyFileSHA256 valid failed: %v", err)
	}
	if err := verifyFileSHA256(tmp, "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Fatal("expected error on SHA256 mismatch")
	}
}
