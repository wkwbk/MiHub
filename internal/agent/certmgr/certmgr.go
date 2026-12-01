package certmgr

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiSub-Go/internal/agent/protocol"
)

const DefaultLetsEncryptDirectory = "https://acme-v02.api.letsencrypt.org/directory"

// Manager manages TLS certificates on a Worker node or Master Agent under CertsDir/{safeDomain}/(fullchain.pem|privkey.pem).
type Manager struct {
	CertsDir           string
	ACMEBin            string
	DirectoryURL       string
	HTTPAddr           string
	DNSPropagationWait time.Duration
	HTTPClient         *http.Client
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
		HTTPClient:   &http.Client{Timeout: 30 * time.Second},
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

// CertPaths returns the standard fullchain.pem and privkey.pem paths for a normalized domain.
func (m *Manager) CertPaths(domain string) (certFile, keyFile string) {
	domainDir := filepath.Join(m.CertsDir, SafeDomainDir(domain))
	return filepath.Join(domainDir, "fullchain.pem"), filepath.Join(domainDir, "privkey.pem")
}

// ListCerts scans CertsDir and parses X.509 metadata for all managed domain certificates.
func (m *Manager) ListCerts() []protocol.CertInfo {
	entries, err := os.ReadDir(m.CertsDir)
	if err != nil {
		return nil
	}
	out := make([]protocol.CertInfo, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		domain := DomainFromDirName(e.Name())
		if err := ValidateCertDomain(domain); err != nil {
			continue
		}
		info, err := m.ReadCertInfo(domain)
		if err != nil {
			continue
		}
		out = append(out, *info)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Domain < out[j].Domain
	})
	return out
}

// ReadCertInfo reads and parses X.509 certificate metadata for domain.
func (m *Manager) ReadCertInfo(domain string) (*protocol.CertInfo, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, err
	}
	certFile, keyFile := m.CertPaths(d)
	st, err := os.Stat(keyFile)
	if err != nil || st.Size() == 0 {
		return nil, fmt.Errorf("private key missing for %s", d)
	}
	pemBytes, err := os.ReadFile(certFile)
	if err != nil {
		return nil, err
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
		return nil, fmt.Errorf("no CERTIFICATE PEM block found in %s", certFile)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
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
		CertFile:  certFile,
		KeyFile:   keyFile,
		Issuer:    issuer,
		NotAfter:  cert.NotAfter.UTC().Format(time.RFC3339),
		DaysLeft:  daysLeft,
		UpdatedAt: updatedAt,
	}, nil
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

	certFile, keyFile := m.CertPaths(d)
	if err := atomicWriteFile(keyFile, keyPEM, 0o600); err != nil {
		return nil, err
	}
	if err := atomicWriteFile(certFile, certPEM, 0o600); err != nil {
		return nil, err
	}
	return m.ReadCertInfo(d)
}

// ReadCertPEM reads fullchain.pem and privkey.pem bytes for domain.
func (m *Manager) ReadCertPEM(domain string) (certPEM, keyPEM []byte, err error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateCertDomain(d); err != nil {
		return nil, nil, err
	}
	certFile, keyFile := m.CertPaths(d)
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

// Issue issues or renews a TLS certificate for domain using acme.sh if present,
// or falls back to the built-in pure-Go RFC 8555 ACME HTTP-01 standalone client.
func (m *Manager) Issue(ctx context.Context, domain, email string, logFn func(string)) (*protocol.CertInfo, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	if err := ValidateDomain(d); err != nil {
		return nil, err
	}
	if logFn == nil {
		logFn = func(string) {}
	}
	certFile, keyFile := m.CertPaths(d)
	if err := os.MkdirAll(filepath.Dir(certFile), 0o755); err != nil {
		return nil, err
	}

	if acmeBin := m.findAcmeSh(); acmeBin != "" {
		logFn(fmt.Sprintf("[certmgr] issuing %s via acme.sh (%s)", d, acmeBin))
		if err := m.issueWithAcmeSh(ctx, acmeBin, d, strings.TrimSpace(email), certFile, keyFile, logFn); err == nil {
			return m.ReadCertInfo(d)
		} else {
			logFn(fmt.Sprintf("[certmgr] acme.sh failed (%v); falling back to built-in ACME HTTP-01 client", err))
		}
	}

	logFn(fmt.Sprintf("[certmgr] issuing %s via built-in ACME v2 HTTP-01 (%s)", d, m.DirectoryURL))
	if err := m.issueBuiltinACME(ctx, d, strings.TrimSpace(email), logFn); err != nil {
		return nil, err
	}
	return m.ReadCertInfo(d)
}

func (m *Manager) issueWithAcmeSh(ctx context.Context, acmeBin, domain, email, certFile, keyFile string, logFn func(string)) error {
	args := []string{"--issue", "-d", domain, "--standalone", "--server", "letsencrypt"}
	if email != "" {
		args = append(args, "--accountemail", email)
	}
	cmd := exec.CommandContext(ctx, acmeBin, args...)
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

	installCmd := exec.CommandContext(ctx, acmeBin, "--install-cert", "-d", domain,
		"--fullchain-file", certFile,
		"--key-file", keyFile,
	)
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
	certs := m.ListCerts()
	renewed := 0
	var errs []error
	for _, c := range certs {
		if c.DaysLeft > thresholdDays {
			continue
		}
		if _, err := m.Issue(ctx, c.Domain, "", logFn); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Domain, err))
			continue
		}
		renewed++
	}
	return renewed, errs
}
