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
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const (
	certPlaceholderPrefix = "{{MIHUB_SELFSIGNED_CERT:"
	keyPlaceholderPrefix  = "{{MIHUB_SELFSIGNED_KEY:"
	placeholderSuffix     = "}}"
)

// CertPair holds resolved filesystem paths for a provisioned self-signed certificate pair.
type CertPair struct {
	CertFile string
	KeyFile  string
}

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

// CertPlaceholder returns the explicit template token referencing a Worker-provisioned self-signed certificate for domain.
func CertPlaceholder(domain string) string {
	return certPlaceholderPrefix + SanitizeDomain(domain) + placeholderSuffix
}

// KeyPlaceholder returns the explicit template token referencing a Worker-provisioned self-signed private key for domain.
func KeyPlaceholder(domain string) string {
	return keyPlaceholderPrefix + SanitizeDomain(domain) + placeholderSuffix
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

// ProvisionDomains ensures self-signed ECDSA P-256 certificate pairs exist on disk for all declared domains.
func ProvisionDomains(certsDir string, domains []string) (map[string]CertPair, error) {
	if len(domains) == 0 {
		return nil, nil
	}
	baseDir := strings.TrimSpace(certsDir)
	if baseDir == "" {
		baseDir = "./certs"
	}
	seen := make(map[string]struct{}, len(domains))
	uniq := make([]string, 0, len(domains))
	for _, d := range domains {
		safe := SanitizeDomain(d)
		if _, ok := seen[safe]; ok {
			continue
		}
		seen[safe] = struct{}{}
		uniq = append(uniq, safe)
	}
	slices.Sort(uniq)

	pairs := make(map[string]CertPair, len(uniq))
	for _, safe := range uniq {
		certFile, keyFile, err := EnsureCert(baseDir, safe)
		if err != nil {
			return nil, err
		}
		pairs[safe] = CertPair{
			CertFile: certFile,
			KeyFile:  keyFile,
		}
	}
	return pairs, nil
}

func jsonStringLiteral(s string) (string, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// ProvisionAndBind provisions self-signed certificates for all declared domains under certsDir
// and binds their explicit JSON string placeholders in configJSON without unmarshaling or reordering JSON.
func ProvisionAndBind(configJSON, certsDir string, domains []string) (string, error) {
	if strings.TrimSpace(configJSON) == "" {
		return "", nil
	}
	pairs, err := ProvisionDomains(certsDir, domains)
	if err != nil {
		return "", err
	}
	bound := configJSON
	for safe, pair := range pairs {
		certTok, err := jsonStringLiteral(CertPlaceholder(safe))
		if err != nil {
			return "", err
		}
		certVal, err := jsonStringLiteral(pair.CertFile)
		if err != nil {
			return "", err
		}
		keyTok, err := jsonStringLiteral(KeyPlaceholder(safe))
		if err != nil {
			return "", err
		}
		keyVal, err := jsonStringLiteral(pair.KeyFile)
		if err != nil {
			return "", err
		}
		bound = strings.ReplaceAll(bound, certTok, certVal)
		bound = strings.ReplaceAll(bound, keyTok, keyVal)
	}
	if strings.Contains(bound, certPlaceholderPrefix) || strings.Contains(bound, keyPlaceholderPrefix) {
		return "", fmt.Errorf("unresolved self-signed certificate placeholder in config")
	}
	return bound, nil
}
