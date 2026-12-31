package selfsigned

import (
	"crypto/tls"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestEnsureCertRecoversFromCorruptedKeyAndProvisionsBoundConfig(t *testing.T) {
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

	rawCfg := `{"inbounds":[{"type":"hysteria2","tls":{"certificate_path":"` + CertPlaceholder("hy2.test") + `","key_path":"` + KeyPlaceholder("hy2.test") + `"}}]}`
	resolved, err := ProvisionAndBind(rawCfg, certsDir, []string{"hy2.test"})
	if err != nil {
		t.Fatalf("ProvisionAndBind failed: %v", err)
	}
	if strings.Contains(resolved, "{{MIHUB_SELFSIGNED_") {
		t.Fatalf("expected placeholders to be bound, got: %s", resolved)
	}
	// Verify valid JSON escaping on all platforms (including Windows backslash paths).
	var parsed struct {
		Inbounds []struct {
			TLS struct {
				CertPath string `json:"certificate_path"`
				KeyPath  string `json:"key_path"`
			} `json:"tls"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal([]byte(resolved), &parsed); err != nil {
		t.Fatalf("bound config is not valid JSON: %v\n%s", err, resolved)
	}
	if len(parsed.Inbounds) != 1 {
		t.Fatalf("expected 1 inbound, got %d", len(parsed.Inbounds))
	}
	if _, err := tls.LoadX509KeyPair(parsed.Inbounds[0].TLS.CertPath, parsed.Inbounds[0].TLS.KeyPath); err != nil {
		t.Fatalf("bound cert/key pair invalid: %v", err)
	}

	// Undeclared placeholder must fail explicitly instead of leaking into core config.
	if _, err := ProvisionAndBind(rawCfg, certsDir, nil); err == nil {
		t.Fatal("expected error for undeclared self-signed placeholder")
	}
}
