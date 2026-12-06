package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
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

func certFileSHA256(cert *tls.Certificate) string {
	if cert == nil || len(cert.Certificate) == 0 {
		return ""
	}
	sum := sha256.Sum256(cert.Certificate[0])
	return hex.EncodeToString(sum[:])
}

func isReusableSelfSignedCert(certFile, keyFile string, now time.Time) (string, bool) {
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil || len(pair.Certificate) == 0 {
		return "", false
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return "", false
	}
	if now.Before(leaf.NotBefore) || leaf.NotAfter.Sub(now) < 30*24*time.Hour {
		return "", false
	}
	return certFileSHA256(&pair), true
}

func ensureSelfSignedWSCert(certsDir, publicHost string) (certFile, keyFile, sha256Hex string, err error) {
	baseDir := strings.TrimSpace(certsDir)
	if baseDir == "" {
		baseDir = "./certs"
	}
	dir := filepath.Join(baseDir, "ws-selfsigned")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", "", fmt.Errorf("create self-signed cert dir: %w", err)
	}
	certFile = filepath.Join(dir, "fullchain.pem")
	keyFile = filepath.Join(dir, "privkey.pem")

	now := time.Now()
	if fp, ok := isReusableSelfSignedCert(certFile, keyFile, now); ok {
		return certFile, keyFile, fp, nil
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", fmt.Errorf("generate ECDSA key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return "", "", "", fmt.Errorf("generate cert serial: %w", err)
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

	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   cn,
			Organization: []string{"MiHub Worker"},
		},
		NotBefore:             now.Add(-1 * time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           ipAddrs,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", "", fmt.Errorf("create self-signed certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", "", fmt.Errorf("marshal EC private key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	tmpCert := fmt.Sprintf("%s.tmp.%d", certFile, os.Getpid())
	tmpKey := fmt.Sprintf("%s.tmp.%d", keyFile, os.Getpid())
	if err := os.WriteFile(tmpCert, certPEM, 0o644); err != nil {
		return "", "", "", fmt.Errorf("write self-signed cert: %w", err)
	}
	if err := os.WriteFile(tmpKey, keyPEM, 0o600); err != nil {
		_ = os.Remove(tmpCert)
		return "", "", "", fmt.Errorf("write self-signed key: %w", err)
	}
	if err := os.Rename(tmpKey, keyFile); err != nil {
		_ = os.Remove(tmpCert)
		_ = os.Remove(tmpKey)
		return "", "", "", fmt.Errorf("install self-signed key: %w", err)
	}
	if err := os.Rename(tmpCert, certFile); err != nil {
		_ = os.Remove(tmpCert)
		return "", "", "", fmt.Errorf("install self-signed cert: %w", err)
	}

	sum := sha256.Sum256(derBytes)
	return certFile, keyFile, hex.EncodeToString(sum[:]), nil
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
	}, certFileSHA256(&initial), nil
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
