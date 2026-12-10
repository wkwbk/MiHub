package selfsigned

import (
	"crypto/tls"
	"os"
	"strings"
	"testing"
)

func TestEnsureCertRecoversFromCorruptedKeyAndResolvesConfig(t *testing.T) {
	certsDir := t.TempDir()

	certFile, keyFile, err := EnsureCert(certsDir, "example.test")
	if err != nil {
		t.Fatalf("EnsureCert initial failed: %v", err)
	}
	if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
		t.Fatalf("generated cert/key pair invalid: %v", err)
	}

	// Corrupt key.pem to simulate a partial/mismatched write; EnsureCert must detect and regenerate.
	if err := os.WriteFile(keyFile, []byte("corrupted-key"), 0o600); err != nil {
		t.Fatalf("corrupt key file: %v", err)
	}
	certFile2, keyFile2, err := EnsureCert(certsDir, "example.test")
	if err != nil {
		t.Fatalf("EnsureCert recovery failed: %v", err)
	}
	if _, err := tls.LoadX509KeyPair(certFile2, keyFile2); err != nil {
		t.Fatalf("recovered cert/key pair invalid: %v", err)
	}

	rawCfg := `{"inbounds":[{"type":"hysteria2","tls":{"certificate_path":"` + Prefix + `hy2.test/cert.pem","key_path":"` + Prefix + `hy2.test/key.pem"}}]}`
	resolved, err := ResolveInConfig(rawCfg, certsDir)
	if err != nil {
		t.Fatalf("ResolveInConfig failed: %v", err)
	}
	if strings.Contains(resolved, Prefix) {
		t.Fatalf("expected placeholder prefix to be resolved, got: %s", resolved)
	}
}
