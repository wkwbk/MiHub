package selfsigned

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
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

	"github.com/wkwbk/MiHub/internal/releaseutil"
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

// SelfSignedPairSpec configures a persisted self-signed ECDSA P-256 certificate pair.
type SelfSignedPairSpec struct {
	Dir                   string
	DirPerm               os.FileMode
	CertFilename          string
	KeyFilename           string
	CommonName            string
	Organization          []string
	DNSNames              []string
	IPAddresses           []net.IP
	ValidFor              time.Duration
	MinValidity           time.Duration
	CheckNotBefore        bool
	BasicConstraintsValid bool
	PKCS8Key              bool
}

// CertSHA256Hex returns the hex-encoded SHA-256 digest of a parsed leaf certificate.
func CertSHA256Hex(cert *tls.Certificate) string {
	if cert == nil || len(cert.Certificate) == 0 {
		return ""
	}
	sum := sha256.Sum256(cert.Certificate[0])
	return hex.EncodeToString(sum[:])
}

func isReusablePair(certFile, keyFile string, minValidity time.Duration, checkNotBefore bool, now time.Time) (string, bool) {
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil || len(pair.Certificate) == 0 {
		return "", false
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return "", false
	}
	if checkNotBefore && now.Before(leaf.NotBefore) {
		return "", false
	}
	if leaf.NotAfter.Sub(now) < minValidity {
		return "", false
	}
	return CertSHA256Hex(&pair), true
}

// EnsureSelfSignedPair loads an existing valid ECDSA P-256 cert+key pair or atomically creates one.
func EnsureSelfSignedPair(spec SelfSignedPairSpec) (certFile, keyFile, sha256Hex string, err error) {
	certMu.Lock()
	defer certMu.Unlock()

	dirPerm := spec.DirPerm
	if dirPerm == 0 {
		dirPerm = 0o755
	}
	if err := os.MkdirAll(spec.Dir, dirPerm); err != nil {
		return "", "", "", fmt.Errorf("create selfsigned dir: %w", err)
	}
	certName := spec.CertFilename
	if certName == "" {
		certName = "cert.pem"
	}
	keyName := spec.KeyFilename
	if keyName == "" {
		keyName = "key.pem"
	}
	certFile = filepath.Join(spec.Dir, certName)
	keyFile = filepath.Join(spec.Dir, keyName)

	minValidity := spec.MinValidity
	if minValidity <= 0 {
		minValidity = 24 * time.Hour
	}
	now := time.Now()
	if fp, ok := isReusablePair(certFile, keyFile, minValidity, spec.CheckNotBefore, now); ok {
		return certFile, keyFile, fp, nil
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", fmt.Errorf("generate ECDSA key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", "", fmt.Errorf("generate serial: %w", err)
	}
	validFor := spec.ValidFor
	if validFor <= 0 {
		validFor = 3650 * 24 * time.Hour
	}
	utcNow := now.UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   spec.CommonName,
			Organization: spec.Organization,
		},
		NotBefore:             utcNow.Add(-1 * time.Hour),
		NotAfter:              utcNow.Add(validFor),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: spec.BasicConstraintsValid,
		DNSNames:              spec.DNSNames,
		IPAddresses:           spec.IPAddresses,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", "", fmt.Errorf("create self-signed certificate: %w", err)
	}
	var keyBlock *pem.Block
	if spec.PKCS8Key {
		keyBytes, err := x509.MarshalPKCS8PrivateKey(priv)
		if err != nil {
			return "", "", "", fmt.Errorf("marshal PKCS8 private key: %w", err)
		}
		keyBlock = &pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes}
	} else {
		keyDER, err := x509.MarshalECPrivateKey(priv)
		if err != nil {
			return "", "", "", fmt.Errorf("marshal EC private key: %w", err)
		}
		keyBlock = &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(keyBlock)
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return "", "", "", fmt.Errorf("verify generated selfsigned key pair: %w", err)
	}

	prevKey, prevKeyErr := os.ReadFile(keyFile)
	if err := releaseutil.AtomicWriteFile(keyFile, keyPEM, 0o600); err != nil {
		return "", "", "", fmt.Errorf("write selfsigned key: %w", err)
	}
	if err := releaseutil.AtomicWriteFile(certFile, certPEM, 0o644); err != nil {
		if prevKeyErr == nil {
			_ = releaseutil.AtomicWriteFile(keyFile, prevKey, 0o600)
		} else {
			_ = os.Remove(keyFile)
		}
		return "", "", "", fmt.Errorf("write selfsigned cert: %w", err)
	}
	sum := sha256.Sum256(derBytes)
	return certFile, keyFile, hex.EncodeToString(sum[:]), nil
}

// EnsureCert loads an existing valid matching self-signed ECDSA P-256 cert+key pair
// or atomically creates one in certsDir/selfsigned/<domain>.
func EnsureCert(certsDir, domain string) (certFile, keyFile string, err error) {
	safe := SanitizeDomain(domain)
	spec := SelfSignedPairSpec{
		Dir:          filepath.Join(certsDir, "selfsigned", safe),
		DirPerm:      0o755,
		CertFilename: "cert.pem",
		KeyFilename:  "key.pem",
		CommonName:   safe,
		ValidFor:     3650 * 24 * time.Hour,
		MinValidity:  24 * time.Hour,
		PKCS8Key:     true,
	}
	if ip := net.ParseIP(safe); ip != nil {
		spec.IPAddresses = []net.IP{ip}
	} else {
		spec.DNSNames = []string{safe}
	}
	certFile, keyFile, _, err = EnsureSelfSignedPair(spec)
	return certFile, keyFile, err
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
