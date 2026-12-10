package realityscan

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
	"net/http"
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

	// SSRF guard blocks loopback IP and unsafe hostnames without allowPrivate
	blocked, err := ScanRealityTarget(context.Background(), addr, "localhost", 0, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !blocked.PrivateTarget || blocked.Feasible {
		t.Fatalf("expected privateTarget=true and feasible=false when allowPrivate=false, got %+v", blocked)
	}

	blockedHost, err := ScanRealityTarget(context.Background(), "localhost:443", "localhost", 0, false)
	if err != nil {
		t.Fatalf("unexpected error for localhost: %v", err)
	}
	if !blockedHost.PrivateTarget || blockedHost.Feasible {
		t.Fatalf("expected localhost to be blocked as private/unsafe when allowPrivate=false, got %+v", blockedHost)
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

func startLocalTestHTTPSServer(t *testing.T, cn string, org string, dnsNames []string, headers map[string]string) (string, func()) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject: pkix.Name{
			CommonName:   cn,
			Organization: []string{org},
		},
		NotBefore:   time.Now().Add(-time.Hour),
		NotAfter:    time.Now().Add(24 * time.Hour),
		KeyUsage:    x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:    dnsNames,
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

	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	tlsLn := tls.NewListener(rawLn, &tls.Config{
		Certificates: []tls.Certificate{cert},
		NextProtos:   []string{"h2", "http/1.1"},
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
	})

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	srv := &http.Server{
		Protocols: protocols,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for k, v := range headers {
				w.Header().Set(k, v)
			}
			w.WriteHeader(http.StatusOK)
		}),
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(tlsLn)
	}()

	return rawLn.Addr().String(), func() {
		_ = srv.Close()
		<-done
	}
}

func TestDefaultRealityScanCandidatesExcludeCloudflare(t *testing.T) {
	for _, target := range DefaultRealityScanCandidates {
		host, _, err := splitRealityTarget(target)
		if err != nil {
			t.Fatalf("invalid default candidate %q: %v", target, err)
		}
		if isCloudflareHostname(host) {
			t.Fatalf("default candidate %q must not be a Cloudflare hostname", target)
		}
		if ip := net.ParseIP(host); ip != nil && isCloudflareIP(ip) {
			t.Fatalf("default candidate %q must not be a Cloudflare IP", target)
		}
	}
}

func TestCloudflareHostAndIPDetection(t *testing.T) {
	cfHosts := []string{
		"www.cloudflare.com",
		"cloudflare.com.",
		"*.cloudflare.com",
		"sni.cloudflaressl.com",
		"example.cdn.cloudflare.net",
		"my-site.pages.dev",
		"my-worker.workers.dev",
		"pub.r2.dev",
		"demo.trycloudflare.com",
		"abc.cfargotunnel.com",
		"one.one.one.one",
	}
	for _, h := range cfHosts {
		if !isCloudflareHostname(h) {
			t.Errorf("expected %q to be detected as Cloudflare hostname", h)
		}
	}

	nonCFHosts := []string{
		"www.apple.com",
		"www.microsoft.com",
		"d123.cloudfront.net",
		"notcloudflare.example.com",
		"mycloudflareblog.com",
	}
	for _, h := range nonCFHosts {
		if isCloudflareHostname(h) {
			t.Errorf("expected %q NOT to be detected as Cloudflare hostname", h)
		}
	}

	cfIPs := []string{
		"1.1.1.1",
		"1.0.0.1",
		"104.16.132.229",
		"104.26.10.233",
		"172.67.180.5",
		"162.159.137.232",
		"198.41.192.7",
		"2606:4700::6810:7b60",
		"2a06:98c1:3101::6812:202f",
	}
	for _, raw := range cfIPs {
		if !isCloudflareIP(net.ParseIP(raw)) {
			t.Errorf("expected %q to be detected as Cloudflare IP", raw)
		}
	}

	nonCFIPs := []string{
		"8.8.8.8",
		"17.253.144.10",
		"23.218.216.217",
		"127.0.0.1",
		"2607:f8b0:4004:c0b::5b",
	}
	for _, raw := range nonCFIPs {
		if isCloudflareIP(net.ParseIP(raw)) {
			t.Errorf("expected %q NOT to be detected as Cloudflare IP", raw)
		}
	}
}

func TestScanRealityTargetExcludesCloudflareTargets(t *testing.T) {
	cases := []struct {
		target string
		sni    string
	}{
		{"www.cloudflare.com:443", "www.cloudflare.com"},
		{"app.pages.dev:443", "app.pages.dev"},
		{"104.16.132.229:443", ""},
		{"1.1.1.1:443", ""},
		{"[2606:4700::6810:7b60]:443", ""},
	}
	for _, tc := range cases {
		res, err := ScanRealityTarget(context.Background(), tc.target, tc.sni, 0, false)
		if err != nil {
			t.Fatalf("ScanRealityTarget(%q) returned unexpected error: %v", tc.target, err)
		}
		if !res.Cloudflare || res.Feasible {
			t.Fatalf("expected Cloudflare=true and Feasible=false for %q, got %+v", tc.target, res)
		}
	}
}

func TestScanRealityTargetExcludesCloudflareCertAndHTTPHeaders(t *testing.T) {
	cfCertAddr, stopCFCert := startLocalTestHTTPSServer(
		t,
		"sni.cloudflaressl.com",
		"Cloudflare, Inc.",
		[]string{"sni.cloudflaressl.com", "example.com"},
		map[string]string{"Server": "nginx"},
	)
	defer stopCFCert()

	cfHeaderAddr, stopCFHeader := startLocalTestHTTPSServer(
		t,
		"localhost",
		"Example Corp",
		[]string{"localhost", "shop.example.com"},
		map[string]string{"Server": "cloudflare", "CF-Ray": "a661aea5cb75b098-IAD"},
	)
	defer stopCFHeader()

	cleanAddr, stopClean := startLocalTestHTTPSServer(
		t,
		"localhost",
		"Example Corp",
		[]string{"localhost", "clean.example.com"},
		map[string]string{"Server": "Apple"},
	)
	defer stopClean()

	certRes, err := ScanRealityTarget(context.Background(), cfCertAddr, "example.com", 0, true)
	if err != nil {
		t.Fatalf("unexpected error for cf cert server: %v", err)
	}
	if !certRes.Cloudflare || certRes.Feasible {
		t.Fatalf("expected Cloudflare cert target to be excluded, got %+v", certRes)
	}

	hdrRes, err := ScanRealityTarget(context.Background(), cfHeaderAddr, "localhost", 0, true)
	if err != nil {
		t.Fatalf("unexpected error for cf header server: %v", err)
	}
	if !hdrRes.Cloudflare || hdrRes.Feasible {
		t.Fatalf("expected Cloudflare HTTP header target (BYOIP) to be excluded, got %+v", hdrRes)
	}

	cleanRes, err := ScanRealityTarget(context.Background(), cleanAddr, "localhost", 0, true)
	if err != nil {
		t.Fatalf("unexpected error for clean server: %v", err)
	}
	if cleanRes.Cloudflare {
		t.Fatalf("expected non-Cloudflare server not to be flagged as Cloudflare, got %+v", cleanRes)
	}
	if !cleanRes.TLS13 || !cleanRes.H2 || !cleanRes.X25519 {
		t.Fatalf("expected clean server to negotiate TLS1.3/h2/X25519, got %+v", cleanRes)
	}

	results, filtered := ScanRealityCandidatesWithStats(
		context.Background(),
		[]string{cleanAddr, cfHeaderAddr, "www.cloudflare.com:443", "104.16.132.229:443"},
		true,
	)
	if filtered != 3 {
		t.Fatalf("expected 3 filtered Cloudflare targets, got %d (results=%+v)", filtered, results)
	}
	if len(results) != 1 || results[0].Cloudflare {
		t.Fatalf("expected exactly 1 non-Cloudflare result remaining, got %+v", results)
	}
}
