package certmgr

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const (
	DefaultLetsEncryptDirectory = "https://acme-v02.api.letsencrypt.org/directory"
	certListCacheTTL            = 60 * time.Second
	masterManagedMarkerFile     = ".managed-by-master"
)

type cachedCertEntry struct {
	info     protocol.CertInfo
	notAfter time.Time
}

// Manager manages TLS certificates on a Worker node or Master Agent under CertsDir/{safeDomain}/(fullchain.pem|privkey.pem).
type Manager struct {
	CertsDir               string
	ACMEBin                string
	DirectoryURL           string
	HTTPAddr               string
	DNSPropagationWait     time.Duration
	DNSPropagationInterval time.Duration
	DNSLookupTXT           func(ctx context.Context, name string) ([]string, error)
	HTTPClient             *http.Client

	ioMu        sync.RWMutex
	cacheMu     sync.Mutex
	cacheValid  bool
	cacheExpiry time.Time
	cachedCerts []cachedCertEntry
}

// NewManager creates a Manager with normalized paths and defaults.
func NewManager(certsDir, httpAddr string) *Manager {
	dir := strings.TrimSpace(certsDir)
	if dir == "" {
		dir = "./certs"
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	} else {
		dir = filepath.Clean(dir)
	}
	addr := strings.TrimSpace(httpAddr)
	if addr == "" {
		addr = ":80"
	}
	return &Manager{
		CertsDir:     dir,
		DirectoryURL: DefaultLetsEncryptDirectory,
		HTTPAddr:     addr,
		HTTPClient:   netutil.NewPooledHTTPClient(30 * time.Second),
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
func (m *Manager) CertDir(domain string) string {
	return filepath.Join(m.CertsDir, SafeDomainDir(domain))
}

// CertPaths returns the standard fullchain.pem and privkey.pem paths for a normalized domain.
func (m *Manager) CertPaths(domain string) (certFile, keyFile string) {
	domainDir := m.CertDir(domain)
	return filepath.Join(domainDir, "fullchain.pem"), filepath.Join(domainDir, "privkey.pem")
}

// IsMasterManaged reports whether a certificate on disk is wildcard or tagged as synced by Master.
func (m *Manager) IsMasterManaged(domain string) bool {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return false
	}
	if strings.HasPrefix(d, "*.") {
		return true
	}
	_, err := os.Stat(filepath.Join(m.CertDir(d), masterManagedMarkerFile))
	return err == nil
}

// InvalidateCache clears the cached ListCerts metadata so the next ListCerts call rescans CertsDir.
func (m *Manager) InvalidateCache() {
	m.cacheMu.Lock()
	m.cacheValid = false
	m.cacheExpiry = time.Time{}
	m.cachedCerts = nil
	m.cacheMu.Unlock()
}

// ListCerts scans CertsDir and parses X.509 metadata for all managed domain certificates.
// Results are cached briefly (60s) and invalidated on certificate mutations.
func (m *Manager) ListCerts() []protocol.CertInfo {
	now := time.Now()
	m.cacheMu.Lock()
	if m.cacheValid && now.Before(m.cacheExpiry) {
		out := make([]protocol.CertInfo, len(m.cachedCerts))
		for i, entry := range m.cachedCerts {
			info := entry.info
			info.DaysLeft = int(entry.notAfter.Sub(now).Hours() / 24)
			out[i] = info
		}
		m.cacheMu.Unlock()
		return out
	}
	m.cacheMu.Unlock()

	entries, err := os.ReadDir(m.CertsDir)
	if err != nil {
		m.cacheMu.Lock()
		m.cacheValid = true
		m.cacheExpiry = time.Now().Add(certListCacheTTL)
		m.cachedCerts = nil
		m.cacheMu.Unlock()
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
		info, notAfter, err := m.readCertInfoWithExpiry(domain)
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

	m.cacheMu.Lock()
	m.cacheValid = true
	m.cacheExpiry = time.Now().Add(certListCacheTTL)
	m.cachedCerts = cached
	out := make([]protocol.CertInfo, len(cached))
	for i, entry := range cached {
		out[i] = entry.info
	}
	m.cacheMu.Unlock()
	return out
}

// ReadCertInfo reads and parses X.509 certificate metadata for domain.
func (m *Manager) ReadCertInfo(domain string) (*protocol.CertInfo, error) {
	info, _, err := m.readCertInfoWithExpiry(domain)
	return info, err
}

func (m *Manager) readCertInfoWithExpiry(domain string) (*protocol.CertInfo, time.Time, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, time.Time{}, err
	}
	certFile, keyFile := m.CertPaths(d)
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

	issuer := strings.TrimSpace(cert.Issuer.CommonName)
	if issuer == "" && len(cert.Issuer.Organization) > 0 {
		issuer = cert.Issuer.Organization[0]
	}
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
func (m *Manager) InstallCertPEM(domain string, certPEM, keyPEM []byte) (*protocol.CertInfo, error) {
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

	certFile, keyFile := m.CertPaths(d)
	m.ioMu.Lock()
	err := m.installCertPairAtomicLocked(certFile, keyFile, certPEM, keyPEM)
	m.ioMu.Unlock()
	if err != nil {
		return nil, err
	}
	m.InvalidateCache()
	return m.ReadCertInfo(d)
}

func (m *Manager) installCertPairAtomicLocked(certFile, keyFile string, certPEM, keyPEM []byte) error {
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
func (m *Manager) InstallMasterManagedCertPEM(domain string, certPEM, keyPEM []byte) (*protocol.CertInfo, error) {
	info, err := m.InstallCertPEM(domain, certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	markerPath := filepath.Join(m.CertDir(info.Domain), masterManagedMarkerFile)
	if err := releaseutil.AtomicWriteFile(markerPath, []byte("master\n"), 0o644); err != nil {
		return nil, err
	}
	return info, nil
}

// DeleteCert removes the stored certificate files for domain and invalidates cached metadata.
func (m *Manager) DeleteCert(domain string) error {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return err
	}
	cleanBase := filepath.Clean(m.CertsDir)
	domainDir := filepath.Clean(filepath.Join(cleanBase, SafeDomainDir(d)))
	rel, err := filepath.Rel(cleanBase, domainDir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("invalid certificate directory path for %s", domain)
	}
	m.ioMu.Lock()
	rmErr := os.RemoveAll(domainDir)
	m.ioMu.Unlock()
	if rmErr != nil {
		return rmErr
	}
	m.InvalidateCache()
	return nil
}

// ReadCertPEM reads fullchain.pem and privkey.pem bytes for domain.
func (m *Manager) ReadCertPEM(domain string) (certPEM, keyPEM []byte, err error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, nil, err
	}
	certFile, keyFile := m.CertPaths(d)
	m.ioMu.RLock()
	defer m.ioMu.RUnlock()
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

func (m *Manager) findAcmeSh() string {
	if strings.TrimSpace(m.ACMEBin) != "" {
		if p, err := exec.LookPath(m.ACMEBin); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("acme.sh"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidate := filepath.Join(home, ".acme.sh", "acme.sh")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func acmeShKeyLength(keyType string) string {
	switch keyType {
	case KeyTypeECDSAP384:
		return "ec-384"
	case KeyTypeRSA2048:
		return "2048"
	default:
		return "ec-256"
	}
}

func isECDSAKeyType(keyType string) bool {
	return keyType == KeyTypeECDSAP256 || keyType == KeyTypeECDSAP384
}

// Issue issues or renews a TLS certificate for domain using the default ECDSA P-256 key type.
func (m *Manager) Issue(ctx context.Context, domain, email string, logFn func(string)) (*protocol.CertInfo, error) {
	return m.IssueWithKeyType(ctx, domain, email, KeyTypeECDSAP256, logFn)
}

// IssueWithKeyType issues or renews a TLS certificate for domain using acme.sh if present,
// or falls back to the built-in pure-Go RFC 8555 ACME HTTP-01 standalone client.
func (m *Manager) IssueWithKeyType(ctx context.Context, domain, email, keyType string, logFn func(string)) (*protocol.CertInfo, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateDomain(d); err != nil {
		return nil, err
	}
	normKeyType, err := NormalizeKeyType(keyType)
	if err != nil {
		return nil, err
	}
	if logFn == nil {
		logFn = func(string) {}
	}
	certFile, keyFile := m.CertPaths(d)
	if err := os.MkdirAll(filepath.Dir(certFile), 0o755); err != nil {
		return nil, err
	}

	existingInfo, readErr := m.ReadCertInfo(d)
	forceKeyChange := readErr == nil && existingInfo != nil && existingInfo.KeyType != "" && existingInfo.KeyType != normKeyType

	if acmeBin := m.findAcmeSh(); acmeBin != "" {
		logFn(fmt.Sprintf("[certmgr] issuing %s via acme.sh (%s, keyType=%s)", d, acmeBin, normKeyType))
		if err := m.issueWithAcmeSh(ctx, acmeBin, d, strings.TrimSpace(email), normKeyType, forceKeyChange, certFile, keyFile, logFn); err == nil {
			_ = os.Remove(filepath.Join(m.CertDir(d), masterManagedMarkerFile))
			m.InvalidateCache()
			return m.ReadCertInfo(d)
		} else {
			logFn(fmt.Sprintf("[certmgr] acme.sh failed (%v); falling back to built-in ACME HTTP-01 client", err))
		}
	}

	logFn(fmt.Sprintf("[certmgr] issuing %s via built-in ACME v2 HTTP-01 (%s, keyType=%s)", d, m.DirectoryURL, normKeyType))
	if err := m.issueBuiltinACME(ctx, d, strings.TrimSpace(email), normKeyType, logFn); err != nil {
		return nil, err
	}
	_ = os.Remove(filepath.Join(m.CertDir(d), masterManagedMarkerFile))
	m.InvalidateCache()
	return m.ReadCertInfo(d)
}

func (m *Manager) issueWithAcmeSh(ctx context.Context, acmeBin, domain, email, keyType string, forceKeyChange bool, certFile, keyFile string, logFn func(string)) error {
	issueCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	args := []string{"--issue", "-d", domain, "--standalone", "--server", "letsencrypt", "--keylength", acmeShKeyLength(keyType)}
	if forceKeyChange {
		args = append(args, "--force")
	}
	if email != "" {
		args = append(args, "--accountemail", email)
	}
	cmd := exec.CommandContext(issueCtx, acmeBin, args...)
	out, err := cmd.CombinedOutput()
	if len(out) > 0 {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if t := strings.TrimSpace(line); t != "" {
				logFn("[acme.sh] " + t)
			}
		}
	}
	// Exit code 2 means cert is already valid and skipped; still install/sync files
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 2 {
			return fmt.Errorf("acme.sh --issue: %w", err)
		}
	}

	installArgs := []string{"--install-cert", "-d", domain}
	if isECDSAKeyType(keyType) {
		installArgs = append(installArgs, "--ecc")
	}
	installArgs = append(installArgs,
		"--fullchain-file", certFile,
		"--key-file", keyFile,
	)
	installCmd := exec.CommandContext(issueCtx, acmeBin, installArgs...)
	iOut, iErr := installCmd.CombinedOutput()
	if len(iOut) > 0 {
		for _, line := range strings.Split(strings.TrimSpace(string(iOut)), "\n") {
			if t := strings.TrimSpace(line); t != "" {
				logFn("[acme.sh] " + t)
			}
		}
	}
	if iErr != nil {
		return fmt.Errorf("acme.sh --install-cert: %w", iErr)
	}
	return nil
}

// RenewDueCerts checks all managed certificates and renews any with DaysLeft <= thresholdDays.
func (m *Manager) RenewDueCerts(ctx context.Context, thresholdDays int, logFn func(string)) (int, []error) {
	if thresholdDays <= 0 {
		thresholdDays = 30
	}
	m.InvalidateCache()
	certs := m.ListCerts()
	renewed := 0
	var errs []error
	for _, c := range certs {
		if c.DaysLeft > thresholdDays {
			continue
		}
		if m.IsMasterManaged(c.Domain) {
			if logFn != nil {
				logFn(fmt.Sprintf("[certmgr] skipping master-managed/wildcard cert %s during worker HTTP-01 auto-renew", c.Domain))
			}
			continue
		}
		keyType, normErr := NormalizeKeyType(c.KeyType)
		if normErr != nil {
			keyType = KeyTypeECDSAP256
		}
		if _, err := m.IssueWithKeyType(ctx, c.Domain, "", keyType, logFn); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Domain, err))
			continue
		}
		renewed++
	}
	if renewed > 0 {
		m.InvalidateCache()
	}
	return renewed, errs
}
