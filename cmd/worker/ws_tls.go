package main

import (
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
)

func ensureSelfSignedWSCert(certsDir, publicHost string) (certFile, keyFile, sha256Hex string, err error) {
	baseDir := strings.TrimSpace(certsDir)
	if baseDir == "" {
		baseDir = "./certs"
	}

	dnsNames := []string{"localhost"}
	ipAddrs := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	cleanHost := strings.Trim(strings.TrimSpace(publicHost), "[]")
	cn := "mihub-worker"
	if cleanHost != "" {
		cn = cleanHost
		if ip := net.ParseIP(cleanHost); ip != nil {
			ipAddrs = append(ipAddrs, ip)
		} else if !strings.EqualFold(cleanHost, "localhost") {
			dnsNames = append(dnsNames, cleanHost)
		}
	}

	return selfsigned.EnsureSelfSignedPair(selfsigned.SelfSignedPairSpec{
		Dir:                   filepath.Join(baseDir, "ws-selfsigned"),
		DirPerm:               0o700,
		CertFilename:          "fullchain.pem",
		KeyFilename:           "privkey.pem",
		CommonName:            cn,
		Organization:          []string{"MiHub Worker"},
		DNSNames:              dnsNames,
		IPAddresses:           ipAddrs,
		ValidFor:              10 * 365 * 24 * time.Hour,
		MinValidity:           30 * 24 * time.Hour,
		CheckNotBefore:        true,
		BasicConstraintsValid: true,
	})
}

type reloadingCertProvider struct {
	certFile string
	keyFile  string

	mu          sync.RWMutex
	cert        *tls.Certificate
	certModTime time.Time
	keyModTime  time.Time
	lastCheck   time.Time
}

func newReloadingTLSConfig(certFile, keyFile string) (*tls.Config, string, error) {
	initial, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, "", err
	}
	cStat, _ := os.Stat(certFile)
	kStat, _ := os.Stat(keyFile)
	p := &reloadingCertProvider{
		certFile:  certFile,
		keyFile:   keyFile,
		cert:      &initial,
		lastCheck: time.Now(),
	}
	if cStat != nil {
		p.certModTime = cStat.ModTime()
	}
	if kStat != nil {
		p.keyModTime = kStat.ModTime()
	}
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: p.getCertificate,
	}, selfsigned.CertSHA256Hex(&initial), nil
}

func (p *reloadingCertProvider) getCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	now := time.Now()
	p.mu.RLock()
	cached := p.cert
	needCheck := now.Sub(p.lastCheck) >= 5*time.Second
	p.mu.RUnlock()
	if !needCheck {
		return cached, nil
	}

	cStat, cErr := os.Stat(p.certFile)
	kStat, kErr := os.Stat(p.keyFile)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lastCheck = now
	if cErr != nil || kErr != nil {
		return p.cert, nil
	}
	if cStat.ModTime().Equal(p.certModTime) && kStat.ModTime().Equal(p.keyModTime) {
		return p.cert, nil
	}
	next, err := tls.LoadX509KeyPair(p.certFile, p.keyFile)
	if err != nil {
		return p.cert, nil
	}
	p.cert = &next
	p.certModTime = cStat.ModTime()
	p.keyModTime = kStat.ModTime()
	return p.cert, nil
}
