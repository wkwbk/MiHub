package probe

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"
)

func startLocalTestTLSServer(t *testing.T, nextProtos []string, minVer, maxVer uint16) (string, func()) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost", "test.local"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyBytes, _ := x509.MarshalECPrivateKey(priv)
	cert, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes}),
	)
	if err != nil {
		t.Fatalf("X509KeyPair: %v", err)
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   nextProtos,
		MinVersion:   minVer,
		MaxVersion:   maxVer,
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if tc, ok := c.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
			}(conn)
		}
	}()

	return ln.Addr().String(), func() {
		_ = ln.Close()
		<-done
	}
}

func TestScanRealityTargetPrivateGuardAndHandshake(t *testing.T) {
	addr, cleanup := startLocalTestTLSServer(t, []string{"h2", "http/1.1"}, tls.VersionTLS13, tls.VersionTLS13)
	defer cleanup()

	// SSRF guard blocks loopback without allowPrivate
	blocked, err := ScanRealityTarget(context.Background(), addr, "localhost", 0, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !blocked.PrivateTarget || blocked.Feasible {
		t.Fatalf("expected privateTarget=true and feasible=false when allowPrivate=false, got %+v", blocked)
	}

	// With allowPrivate=true, captures TLS 1.3, h2, X25519, SANs, cert chain bytes
	res, err := ScanRealityTarget(context.Background(), addr, "localhost", 0, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.TLS13 || !res.H2 || !res.X25519 {
		t.Fatalf("expected TLS13=true H2=true X25519=true, got tls=%q alpn=%q curve=%q reason=%q", res.TLSVersion, res.ALPN, res.CurveID, res.Reason)
	}
	if res.CertChainBytes == 0 || len(res.ServerNames) < 2 {
		t.Fatalf("expected non-zero cert chain and SANs, got bytes=%d sans=%v", res.CertChainBytes, res.ServerNames)
	}
}

func TestParseRealityCandidateInputs(t *testing.T) {
	def := ParseRealityCandidateInputs(nil)
	if len(def) != len(DefaultRealityScanCandidates) {
		t.Fatalf("expected default candidates, got %d", len(def))
	}

	parsed := ParseRealityCandidateInputs([]string{"https://example.com/path, 198.51.100.0/30, 8.8.8.8:8443"})
	if len(parsed) != 6 {
		t.Fatalf("expected 6 expanded targets (example.com:443 + 4 CIDR IPs + 8.8.8.8:8443), got %d: %v", len(parsed), parsed)
	}
}
