package selfsigned

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Prefix marks placeholder self-signed TLS certificate paths inside generated sing-box configs.
const Prefix = "./certs/selfsigned/"

var certMu sync.Mutex

// SanitizeDomain normalizes a domain name for safe use as a self-signed cert directory name.
func SanitizeDomain(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d == "" {
		return "bing.com"
	}
	var b strings.Builder
	for _, r := range d {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" || strings.Contains(out, "..") {
		return "bing.com"
	}
	return out
}

// Paths returns canonical relative self-signed certificate and key paths for a domain.
func Paths(domain string) (certPath, keyPath string) {
	safe := SanitizeDomain(domain)
	return fmt.Sprintf("%s%s/cert.pem", Prefix, safe), fmt.Sprintf("%s%s/key.pem", Prefix, safe)
}

func writeFileAtomic(dst string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(dst)
	tmp, err := os.CreateTemp(dir, filepath.Base(dst)+".tmp.*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// EnsureCert loads an existing valid matching self-signed ECDSA P-256 cert+key pair
// or atomically creates one in certsDir/selfsigned/<domain>.
func EnsureCert(certsDir, domain string) (certFile, keyFile string, err error) {
	certMu.Lock()
	defer certMu.Unlock()

	safe := SanitizeDomain(domain)
	dir := filepath.Join(certsDir, "selfsigned", safe)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", fmt.Errorf("create selfsigned dir: %w", err)
	}
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")

	if pair, loadErr := tls.LoadX509KeyPair(certFile, keyFile); loadErr == nil && len(pair.Certificate) > 0 {
		if parsed, parseErr := x509.ParseCertificate(pair.Certificate[0]); parseErr == nil {
			if time.Now().Add(24 * time.Hour).Before(parsed.NotAfter) {
				return certFile, keyFile, nil
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate ECDSA key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", fmt.Errorf("generate serial: %w", err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: safe},
		NotBefore:    now.Add(-1 * time.Hour),
		NotAfter:     now.Add(3650 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{safe},
	}
	if ip := net.ParseIP(safe); ip != nil {
		tmpl.DNSNames = nil
		tmpl.IPAddresses = []net.IP{ip}
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", fmt.Errorf("create self-signed certificate: %w", err)
	}
	keyBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", "", fmt.Errorf("marshal PKCS8 private key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes})
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return "", "", fmt.Errorf("verify generated selfsigned key pair: %w", err)
	}
	if err := writeFileAtomic(keyFile, keyPEM, 0o600); err != nil {
		return "", "", fmt.Errorf("write selfsigned key: %w", err)
	}
	if err := writeFileAtomic(certFile, certPEM, 0o644); err != nil {
		return "", "", fmt.Errorf("write selfsigned cert: %w", err)
	}
	return certFile, keyFile, nil
}

// ResolveInConfig ensures any self-signed placeholder paths inside a sing-box JSON config exist under certsDir
// and rewrites them to resolved paths.
func ResolveInConfig(configJSON, certsDir string) (string, error) {
	if strings.TrimSpace(configJSON) == "" {
		return "", nil
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(configJSON), &root); err != nil {
		return "", err
	}
	modified := false
	for _, sectionKey := range []string{"inbounds", "endpoints"} {
		items, _ := root[sectionKey].([]any)
		for _, item := range items {
			ibMap, ok := item.(map[string]any)
			if !ok {
				continue
			}
			tlsMap, ok := ibMap["tls"].(map[string]any)
			if !ok {
				continue
			}
			certPath, _ := tlsMap["certificate_path"].(string)
			if strings.HasPrefix(certPath, Prefix) {
				rest := strings.TrimPrefix(certPath, Prefix)
				domain := strings.Split(rest, "/")[0]
				resolvedCert, resolvedKey, err := EnsureCert(certsDir, domain)
				if err != nil {
					return "", err
				}
				tlsMap["certificate_path"] = resolvedCert
				tlsMap["key_path"] = resolvedKey
				modified = true
			}
		}
	}
	if !modified {
		return configJSON, nil
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	return string(out) + "\n", nil
}
