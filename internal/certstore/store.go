package certstore

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const (
	masterManagedMarkerFile = ".master-managed"
	certListCacheTTL        = 60 * time.Second
)

type cachedCertEntry struct {
	info     protocol.CertInfo
	notAfter time.Time
}

// Store manages certificate directories, PEM validation, caching, and atomic persistence.
type Store struct {
	CertsDir string

	ioMu sync.RWMutex

	cacheMu     sync.Mutex
	cacheValid  bool
	cacheExpiry time.Time
	cachedCerts []cachedCertEntry
}

// New creates a Store rooted at certsDir.
func New(certsDir string) *Store {
	dir := strings.TrimSpace(certsDir)
	if dir == "" {
		dir = "./certs"
	}
	return &Store{
		CertsDir: dir,
	}
}

// ValidateDomain ensures domain is a safe single DNS hostname (no path traversal, wildcard, or IP).
func ValidateDomain(domain string) error {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d == "" || len(d) > 253 {
		return fmt.Errorf("domain is empty or exceeds 253 characters")
	}
	if strings.ContainsAny(d, "/\\ \t\r\n:") || strings.Contains(d, "..") {
		return fmt.Errorf("domain contains invalid characters: %q", domain)
	}
	if net.ParseIP(d) != nil {
		return fmt.Errorf("IP addresses are not supported for ACME domain certificates: %q", domain)
	}
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		return fmt.Errorf("domain must contain at least one dot: %q", domain)
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return fmt.Errorf("invalid domain label in %q", domain)
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("domain label cannot start or end with hyphen in %q", domain)
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-') {
				return fmt.Errorf("domain contains invalid character %q in %q", ch, domain)
			}
		}
	}
	return nil
}

// ValidateCertDomain validates both single hostnames and wildcard domains (e.g. *.example.com).
func ValidateCertDomain(domain string) error {
	d := strings.ToLower(strings.TrimSpace(domain))
	if strings.HasPrefix(d, "*.") {
		return ValidateDomain(strings.TrimPrefix(d, "*."))
	}
	return ValidateDomain(d)
}

// NormalizeCertDomains trims, validates, and deduplicates a list of certificate domains.
func NormalizeCertDomains(domains []string) ([]string, error) {
	seen := make(map[string]struct{}, len(domains))
	out := make([]string, 0, len(domains))
	for _, raw := range domains {
		d := strings.ToLower(strings.TrimSpace(raw))
		if d == "" {
			continue
		}
		if err := ValidateCertDomain(d); err != nil {
			return nil, err
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one valid domain is required")
	}
	wildBases := make(map[string]string)
	for _, d := range out {
		if strings.HasPrefix(d, "*.") {
			wildBases[strings.TrimPrefix(d, "*.")] = d
		}
	}
	if len(wildBases) > 0 {
		for _, d := range out {
			if strings.HasPrefix(d, "*.") {
				continue
			}
			if dot := strings.IndexByte(d, '.'); dot > 0 {
				parent := d[dot+1:]
				if wild, ok := wildBases[parent]; ok {
					return nil, fmt.Errorf("域名 %q 已被同请求中的通配符 %q 覆盖，请移除其中一个（ACME 不允许同时申请通配符及其一级子域名）", d, wild)
				}
			}
		}
	}
	return out, nil
}

// SafeDomainDir converts a domain (including wildcard *.example.com) into a filesystem-safe directory name.
func SafeDomainDir(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	if strings.HasPrefix(d, "*.") {
		return "_wildcard." + strings.TrimPrefix(d, "*.")
	}
	return d
}

// DomainFromDirName converts a directory name back into its normalized domain (restoring *. for _wildcard.).
func DomainFromDirName(dirName string) string {
	d := strings.ToLower(strings.TrimSpace(dirName))
	if strings.HasPrefix(d, "_wildcard.") {
		return "*." + strings.TrimPrefix(d, "_wildcard.")
	}
	return d
}

// CertDir returns the storage directory for a normalized domain certificate.
func (s *Store) CertDir(domain string) string {
	return filepath.Join(s.CertsDir, SafeDomainDir(domain))
}

// CertPaths returns the standard fullchain.pem and privkey.pem paths for a normalized domain.
func (s *Store) CertPaths(domain string) (certFile, keyFile string) {
	domainDir := s.CertDir(domain)
	return filepath.Join(domainDir, "fullchain.pem"), filepath.Join(domainDir, "privkey.pem")
}

// IsMasterManaged reports whether a certificate on disk is wildcard or tagged as synced by Master.
func (s *Store) IsMasterManaged(domain string) bool {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return false
	}
	if strings.HasPrefix(d, "*.") {
		return true
	}
	_, err := os.Stat(filepath.Join(s.CertDir(d), masterManagedMarkerFile))
	return err == nil
}

// ClearMasterManagedMarker removes the master-managed marker file if present.
func (s *Store) ClearMasterManagedMarker(domain string) {
	d := strings.ToLower(strings.TrimSpace(domain))
	_ = os.Remove(filepath.Join(s.CertDir(d), masterManagedMarkerFile))
}

// InvalidateCache clears the cached ListCerts metadata so the next ListCerts call rescans CertsDir.
func (s *Store) InvalidateCache() {
	s.cacheMu.Lock()
	s.cacheValid = false
	s.cacheExpiry = time.Time{}
	s.cachedCerts = nil
	s.cacheMu.Unlock()
}

// ListCerts scans CertsDir and parses X.509 metadata for all managed domain certificates.
// Results are cached briefly (60s) and invalidated on certificate mutations.
func (s *Store) ListCerts() []protocol.CertInfo {
	now := time.Now()
	s.cacheMu.Lock()
	if s.cacheValid && now.Before(s.cacheExpiry) {
		out := make([]protocol.CertInfo, len(s.cachedCerts))
		for i, entry := range s.cachedCerts {
			info := entry.info
			info.DaysLeft = int(entry.notAfter.Sub(now).Hours() / 24)
			out[i] = info
		}
		s.cacheMu.Unlock()
		return out
	}
	s.cacheMu.Unlock()

	entries, err := os.ReadDir(s.CertsDir)
	if err != nil {
		s.cacheMu.Lock()
		s.cacheValid = true
		s.cacheExpiry = time.Now().Add(certListCacheTTL)
		s.cachedCerts = nil
		s.cacheMu.Unlock()
		return nil
	}
	cached := make([]cachedCertEntry, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		domain := DomainFromDirName(e.Name())
		if err := ValidateCertDomain(domain); err != nil {
			continue
		}
		info, notAfter, err := s.readCertInfoWithExpiry(domain)
		if err != nil {
			continue
		}
		cached = append(cached, cachedCertEntry{
			info:     *info,
			notAfter: notAfter,
		})
	}
	slices.SortFunc(cached, func(a, b cachedCertEntry) int {
		return cmp.Compare(a.info.Domain, b.info.Domain)
	})

	s.cacheMu.Lock()
	s.cacheValid = true
	s.cacheExpiry = time.Now().Add(certListCacheTTL)
	s.cachedCerts = cached
	out := make([]protocol.CertInfo, len(cached))
	for i, entry := range cached {
		out[i] = entry.info
	}
	s.cacheMu.Unlock()
	return out
}

// ReadCertInfo reads and parses X.509 certificate metadata for domain.
func (s *Store) ReadCertInfo(domain string) (*protocol.CertInfo, error) {
	info, _, err := s.readCertInfoWithExpiry(domain)
	return info, err
}

func (s *Store) readCertInfoWithExpiry(domain string) (*protocol.CertInfo, time.Time, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, time.Time{}, err
	}
	certFile, keyFile := s.CertPaths(d)
	st, err := os.Stat(keyFile)
	if err != nil || st.Size() == 0 {
		return nil, time.Time{}, fmt.Errorf("private key missing for %s", d)
	}
	pemBytes, err := os.ReadFile(certFile)
	if err != nil {
		return nil, time.Time{}, err
	}
	var block *pem.Block
	rest := pemBytes
	for {
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type == "CERTIFICATE" {
			break
		}
	}
	if block == nil {
		return nil, time.Time{}, fmt.Errorf("no CERTIFICATE PEM block found in %s", certFile)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, time.Time{}, err
	}

	issuer := FormatCertIssuer(cert.Issuer)
	daysLeft := int(time.Until(cert.NotAfter).Hours() / 24)
	certStat, statErr := os.Stat(certFile)
	updatedAt := ""
	if statErr == nil {
		updatedAt = certStat.ModTime().UTC().Format(time.RFC3339)
	}

	return &protocol.CertInfo{
		Domain:    d,
		DNSNames:  extractNormalizedCertDNSNames(cert, d),
		CertFile:  certFile,
		KeyFile:   keyFile,
		KeyType:   DetectCertKeyType(cert),
		Issuer:    issuer,
		NotAfter:  cert.NotAfter.UTC().Format(time.RFC3339),
		DaysLeft:  daysLeft,
		UpdatedAt: updatedAt,
	}, cert.NotAfter, nil
}

// FormatCertIssuer formats an X.509 issuer name cleanly, combining Organization and CommonName
// when the CommonName alone is an opaque intermediate identifier (e.g. Let's Encrypt "YE2").
func FormatCertIssuer(name pkix.Name) string {
	cn := strings.TrimSpace(name.CommonName)
	org := ""
	for _, o := range name.Organization {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			org = trimmed
			break
		}
	}
	if org != "" && cn != "" {
		cnLower := strings.ToLower(cn)
		orgLower := strings.ToLower(org)
		if strings.Contains(cnLower, orgLower) {
			return cn
		}
		if strings.Contains(orgLower, cnLower) {
			return org
		}
		if fields := strings.Fields(orgLower); len(fields) > 0 {
			firstWord := strings.TrimRight(fields[0], ".,;:")
			if len(firstWord) >= 3 && strings.Contains(cnLower, firstWord) {
				return cn
			}
		}
		return org + " (" + cn + ")"
	}
	if cn != "" {
		return cn
	}
	return org
}

func extractNormalizedCertDNSNames(cert *x509.Certificate, fallbackDomain string) []string {
	if cert == nil {
		if fallbackDomain != "" {
			return []string{fallbackDomain}
		}
		return nil
	}
	seen := make(map[string]struct{}, len(cert.DNSNames)+1)
	out := make([]string, 0, len(cert.DNSNames)+1)
	appendCandidate := func(raw string) {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" {
			return
		}
		if err := ValidateCertDomain(norm); err != nil {
			return
		}
		if _, ok := seen[norm]; ok {
			return
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	for _, name := range cert.DNSNames {
		appendCandidate(name)
	}
	if len(out) == 0 {
		appendCandidate(cert.Subject.CommonName)
	}
	if len(out) == 0 && fallbackDomain != "" {
		appendCandidate(fallbackDomain)
	}
	return out
}

// ParsePrimaryDomainFromPEM parses the first X.509 certificate block in certPEM and extracts its primary domain and valid SAN DNS names.
func ParsePrimaryDomainFromPEM(certPEM []byte) (string, []string, error) {
	var certBlock *pem.Block
	rest := certPEM
	for {
		certBlock, rest = pem.Decode(rest)
		if certBlock == nil || certBlock.Type == "CERTIFICATE" {
			break
		}
	}
	if certBlock == nil {
		return "", nil, fmt.Errorf("invalid certPem: missing CERTIFICATE block")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return "", nil, fmt.Errorf("invalid certPem X.509 certificate: %w", err)
	}
	domains := extractNormalizedCertDNSNames(cert, "")
	if len(domains) == 0 {
		return "", nil, fmt.Errorf("certificate contains no valid DNS SAN or CommonName")
	}
	return domains[0], domains, nil
}

// InstallCertPEM validates and atomically writes PEM certificate & private key files for domain.
func (s *Store) InstallCertPEM(domain string, certPEM, keyPEM []byte) (*protocol.CertInfo, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, err
	}
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return nil, fmt.Errorf("certificate and private key PEM contents are required")
	}

	var certBlock *pem.Block
	rest := certPEM
	for {
		certBlock, rest = pem.Decode(rest)
		if certBlock == nil || certBlock.Type == "CERTIFICATE" {
			break
		}
	}
	if certBlock == nil {
		return nil, fmt.Errorf("invalid certPem: missing CERTIFICATE block")
	}
	if _, err := x509.ParseCertificate(certBlock.Bytes); err != nil {
		return nil, fmt.Errorf("invalid certPem X.509 certificate: %w", err)
	}
	if keyBlock, _ := pem.Decode(keyPEM); keyBlock == nil {
		return nil, fmt.Errorf("invalid keyPem: missing PEM block")
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return nil, fmt.Errorf("certificate and private key do not match: %w", err)
	}

	certFile, keyFile := s.CertPaths(d)
	s.ioMu.Lock()
	err := s.installCertPairAtomicLocked(certFile, keyFile, certPEM, keyPEM)
	s.ioMu.Unlock()
	if err != nil {
		return nil, err
	}
	s.InvalidateCache()
	return s.ReadCertInfo(d)
}

// InstallCertPairAtomic atomically installs certPEM and keyPEM for primaryDomain under ioMu and invalidates cache.
func (s *Store) InstallCertPairAtomic(primaryDomain string, certPEM, keyPEM []byte) error {
	certFile, keyFile := s.CertPaths(primaryDomain)
	s.ioMu.Lock()
	err := s.installCertPairAtomicLocked(certFile, keyFile, certPEM, keyPEM)
	s.ioMu.Unlock()
	if err != nil {
		return err
	}
	s.InvalidateCache()
	return nil
}

func (s *Store) installCertPairAtomicLocked(certFile, keyFile string, certPEM, keyPEM []byte) error {
	if err := os.MkdirAll(filepath.Dir(certFile), 0o755); err != nil {
		return err
	}
	prevKey, prevKeyErr := os.ReadFile(keyFile)
	if err := releaseutil.AtomicWriteFile(keyFile, keyPEM, 0o600); err != nil {
		return err
	}
	if err := releaseutil.AtomicWriteFile(certFile, certPEM, 0o644); err != nil {
		if prevKeyErr == nil {
			_ = releaseutil.AtomicWriteFile(keyFile, prevKey, 0o600)
		} else {
			_ = os.Remove(keyFile)
		}
		return err
	}
	return nil
}

// InstallMasterManagedCertPEM installs a certificate pushed from Master and marks it so Worker HTTP-01 auto-renew skips it.
func (s *Store) InstallMasterManagedCertPEM(domain string, certPEM, keyPEM []byte) (*protocol.CertInfo, error) {
	info, err := s.InstallCertPEM(domain, certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	markerPath := filepath.Join(s.CertDir(info.Domain), masterManagedMarkerFile)
	if err := releaseutil.AtomicWriteFile(markerPath, []byte("master\n"), 0o644); err != nil {
		return nil, err
	}
	return info, nil
}

// DeleteCert removes the stored certificate files for domain and invalidates cached metadata.
func (s *Store) DeleteCert(domain string) error {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return err
	}
	cleanBase := filepath.Clean(s.CertsDir)
	domainDir := filepath.Clean(filepath.Join(cleanBase, SafeDomainDir(d)))
	rel, err := filepath.Rel(cleanBase, domainDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("invalid certificate directory path for %s", domain)
	}
	s.ioMu.Lock()
	rmErr := os.RemoveAll(domainDir)
	s.ioMu.Unlock()
	if rmErr != nil {
		return rmErr
	}
	s.InvalidateCache()
	return nil
}

// ReadCertPEM reads fullchain.pem and privkey.pem bytes for domain.
func (s *Store) ReadCertPEM(domain string) (certPEM, keyPEM []byte, err error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, nil, err
	}
	certFile, keyFile := s.CertPaths(d)
	s.ioMu.RLock()
	defer s.ioMu.RUnlock()
	certPEM, err = os.ReadFile(certFile)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err = os.ReadFile(keyFile)
	if err != nil {
		return nil, nil, err
	}
	return certPEM, keyPEM, nil
}

// LoadOrCreateAccountKey loads or generates the shared P-256 ACME account key under CertsDir.
func (s *Store) LoadOrCreateAccountKey() (*ecdsa.PrivateKey, error) {
	if err := os.MkdirAll(s.CertsDir, 0o755); err != nil {
		return nil, err
	}
	acctPath := filepath.Join(s.CertsDir, "_acme_account.pem")
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	if raw, err := os.ReadFile(acctPath); err == nil {
		if block, _ := pem.Decode(raw); block != nil {
			if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
				return key, nil
			}
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	if err := releaseutil.AtomicWriteFile(acctPath, pemData, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}
