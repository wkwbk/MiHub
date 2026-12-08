package certmgr

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestValidateDomain(t *testing.T) {
	valid := []string{"example.com", "node-1.sub.example.org", "cdn1.test.co"}
	for _, d := range valid {
		if err := ValidateDomain(d); err != nil {
			t.Fatalf("expected valid domain %q, got err: %v", d, err)
		}
	}
	invalid := []string{"", "localhost", "../evil.com", "1.2.3.4", "bad domain.com", "-bad.com", "a..b.com", "sub.com:443"}
	for _, d := range invalid {
		if err := ValidateDomain(d); err == nil {
			t.Fatalf("expected invalid domain %q to fail", d)
		}
	}
}

func TestBuiltinACMEHTTP01Flow(t *testing.T) {
	// Ensure mock HTTP-01 listener binds an ephemeral port cleanly; wait:
	// since issueBuiltinACME uses m.HTTPAddr, let's reserve a free port first or parse mock token check.
	// Better: find a free port via net.Listen and close right before Issue, or check how HTTP-01 test works.
	tmpDir := t.TempDir()

	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Mock Let's Encrypt CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create mock CA cert: %v", err)
	}
	caCert, _ := x509.ParseCertificate(caDER)

	var mu sync.Mutex
	chalStatus := "pending"
	var issuedCertPEM []byte
	const testToken = "test-http01-token-xyz"
	var challengePort string

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-12345")
		switch r.URL.Path {
		case "/directory":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"newNonce":   srv.URL + "/new-nonce",
				"newAccount": srv.URL + "/new-acct",
				"newOrder":   srv.URL + "/new-order",
			})
		case "/new-nonce":
			w.WriteHeader(http.StatusNoContent)
		case "/new-acct":
			w.Header().Set("Location", srv.URL+"/acct/1")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid"})
		case "/new-order":
			w.Header().Set("Location", srv.URL+"/order/1")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         "pending",
				"authorizations": []string{srv.URL + "/authz/1"},
				"finalize":       srv.URL + "/order/1/finalize",
			})
		case "/authz/1":
			mu.Lock()
			st := chalStatus
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": st,
				"challenges": []map[string]string{
					{"type": "http-01", "url": srv.URL + "/chal/1", "token": testToken, "status": st},
				},
			})
		case "/chal/1":
			// Simulate ACME CA fetching /.well-known/acme-challenge/<token> from worker HTTP-01 server
			resp, err := http.Get("http://127.0.0.1:" + challengePort + "/.well-known/acme-challenge/" + testToken)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if !strings.HasPrefix(string(body), testToken+".") {
				http.Error(w, "invalid keyAuthorization", http.StatusForbidden)
				return
			}
			mu.Lock()
			chalStatus = "valid"
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid"})
		case "/order/1/finalize":
			var reqJWS struct {
				Payload string `json:"payload"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqJWS)
			rawPay, _ := base64.RawURLEncoding.DecodeString(reqJWS.Payload)
			var finReq struct {
				CSR string `json:"csr"`
			}
			_ = json.Unmarshal(rawPay, &finReq)
			csrDER, _ := base64.RawURLEncoding.DecodeString(finReq.CSR)
			csr, err := x509.ParseCertificateRequest(csrDER)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			leafTmpl := &x509.Certificate{
				SerialNumber: big.NewInt(42),
				Subject:      csr.Subject,
				DNSNames:     csr.DNSNames,
				NotBefore:    time.Now().Add(-time.Minute),
				NotAfter:     time.Now().Add(90 * 24 * time.Hour),
				KeyUsage:     x509.KeyUsageDigitalSignature,
			}
			leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, csr.PublicKey, caKey)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			issuedCertPEM = append(
				pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
				pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...,
			)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":      "valid",
				"certificate": srv.URL + "/cert/1",
			})
		case "/cert/1":
			w.Header().Set("Content-Type", "application/pem-certificate-chain")
			_, _ = w.Write(issuedCertPEM)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Pick a fixed free port for HTTP-01 server before starting Issue
	challengePort = "28081"
	mgr := NewManager(tmpDir, "127.0.0.1:"+challengePort)
	mgr.ACMEBin = "__nonexistent_acme_sh__"
	mgr.DirectoryURL = srv.URL + "/directory"
	mgr.HTTPClient = srv.Client()

	var logs []string
	info, err := mgr.Issue(context.Background(), "cdn.example.com", "admin@example.com", func(line string) {
		logs = append(logs, line)
	})
	if err != nil {
		t.Fatalf("Issue failed: %v (logs=%v)", err, logs)
	}
	if info.Domain != "cdn.example.com" || info.Issuer != "Mock Let's Encrypt CA" || info.DaysLeft < 85 {
		t.Fatalf("unexpected CertInfo: %+v", info)
	}
	if _, err := os.Stat(info.CertFile); err != nil {
		t.Fatalf("expected fullchain.pem at %s: %v", info.CertFile, err)
	}
	if _, err := os.Stat(info.KeyFile); err != nil {
		t.Fatalf("expected privkey.pem at %s: %v", info.KeyFile, err)
	}

	listed := mgr.ListCerts()
	if len(listed) != 1 || listed[0].Domain != "cdn.example.com" {
		t.Fatalf("expected 1 listed cert, got %+v", listed)
	}
}

func TestWildcardDomainAndInstallCertPEM(t *testing.T) {
	if err := ValidateCertDomain("*.example.com"); err != nil {
		t.Fatalf("expected valid wildcard domain: %v", err)
	}
	if err := ValidateDomain("*.example.com"); err == nil {
		t.Fatalf("expected ValidateDomain to reject wildcard")
	}
	if dir := SafeDomainDir("*.Example.COM"); dir != "_wildcard.example.com" {
		t.Fatalf("SafeDomainDir mismatch: %q", dir)
	}
	if dom := DomainFromDirName("_wildcard.example.com"); dom != "*.example.com" {
		t.Fatalf("DomainFromDirName mismatch: %q", dom)
	}

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(100),
		Subject:      pkix.Name{CommonName: "*.example.com"},
		DNSNames:     []string{"*.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(60 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create self-signed cert: %v", err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	mgr := NewManager(t.TempDir(), "")
	info, err := mgr.InstallCertPEM("*.example.com", certPEM, keyPEM)
	if err != nil {
		t.Fatalf("InstallCertPEM failed: %v", err)
	}
	if info.Domain != "*.example.com" || !strings.Contains(info.CertFile, "_wildcard.example.com") {
		t.Fatalf("unexpected wildcard CertInfo: %+v", info)
	}
	listed := mgr.ListCerts()
	if len(listed) != 1 || listed[0].Domain != "*.example.com" {
		t.Fatalf("expected wildcard cert listed as *.example.com, got %+v", listed)
	}
}

type mockDNS01Provider struct {
	mu           sync.Mutex
	records      map[string]string
	createdCount int
	cleanedCount int
}

func (p *mockDNS01Provider) PresentTXT(_ context.Context, _ string, fqdn, value string) (func(context.Context) error, error) {
	p.mu.Lock()
	if p.records == nil {
		p.records = make(map[string]string)
	}
	p.records[fqdn] = value
	p.createdCount++
	p.mu.Unlock()
	return func(context.Context) error {
		p.mu.Lock()
		delete(p.records, fqdn)
		p.cleanedCount++
		p.mu.Unlock()
		return nil
	}, nil
}

func TestBuiltinACMEDNS01WildcardAndCleanup(t *testing.T) {
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Mock DNS-01 CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)

	dnsProv := &mockDNS01Provider{}
	const dnsToken = "test-dns01-token-abc"

	var mu sync.Mutex
	chalStatus := "pending"
	failValidation := false
	var issuedCertPEM []byte

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-dns-1")
		switch r.URL.Path {
		case "/directory":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"newNonce":   srv.URL + "/new-nonce",
				"newAccount": srv.URL + "/new-acct",
				"newOrder":   srv.URL + "/new-order",
			})
		case "/new-nonce":
			w.WriteHeader(http.StatusNoContent)
		case "/new-acct":
			w.Header().Set("Location", srv.URL+"/acct/1")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid"})
		case "/new-order":
			w.Header().Set("Location", srv.URL+"/order/1")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         "pending",
				"authorizations": []string{srv.URL + "/authz/1"},
				"finalize":       srv.URL + "/order/1/finalize",
			})
		case "/authz/1":
			mu.Lock()
			st := chalStatus
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":     st,
				"identifier": map[string]string{"type": "dns", "value": "*.example.com"},
				"challenges": []map[string]string{
					{"type": "dns-01", "url": srv.URL + "/chal/1", "token": dnsToken, "status": st},
				},
			})
		case "/chal/1":
			mu.Lock()
			shouldFail := failValidation
			mu.Unlock()
			if shouldFail {
				mu.Lock()
				chalStatus = "invalid"
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]string{"status": "invalid"})
				return
			}
			dnsProv.mu.Lock()
			val := dnsProv.records["_acme-challenge.example.com"]
			dnsProv.mu.Unlock()
			if val == "" {
				http.Error(w, "missing TXT record", http.StatusBadRequest)
				return
			}
			mu.Lock()
			chalStatus = "valid"
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid"})
		case "/order/1/finalize":
			var reqJWS struct {
				Payload string `json:"payload"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqJWS)
			rawPay, _ := base64.RawURLEncoding.DecodeString(reqJWS.Payload)
			var finReq struct {
				CSR string `json:"csr"`
			}
			_ = json.Unmarshal(rawPay, &finReq)
			csrDER, _ := base64.RawURLEncoding.DecodeString(finReq.CSR)
			csr, _ := x509.ParseCertificateRequest(csrDER)
			leafTmpl := &x509.Certificate{
				SerialNumber: big.NewInt(99),
				Subject:      csr.Subject,
				DNSNames:     csr.DNSNames,
				NotBefore:    time.Now().Add(-time.Minute),
				NotAfter:     time.Now().Add(90 * 24 * time.Hour),
				KeyUsage:     x509.KeyUsageDigitalSignature,
			}
			leafDER, _ := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, csr.PublicKey, caKey)
			issuedCertPEM = append(
				pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
				pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...,
			)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":      "valid",
				"certificate": srv.URL + "/cert/1",
			})
		case "/cert/1":
			_, _ = w.Write(issuedCertPEM)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(t.TempDir(), "")
	mgr.DirectoryURL = srv.URL + "/directory"
	mgr.HTTPClient = srv.Client()
	mgr.DNSPropagationWait = -1 // skip propagation delay in unit test

	info, err := mgr.IssueCertDNS01(context.Background(), "*.example.com", "ops@example.com", dnsProv, nil)
	if err != nil {
		t.Fatalf("IssueCertDNS01 failed: %v", err)
	}
	if info.Domain != "*.example.com" || info.Issuer != "Mock DNS-01 CA" {
		t.Fatalf("unexpected DNS-01 CertInfo: %+v", info)
	}
	if dnsProv.createdCount != 1 || dnsProv.cleanedCount != 1 || len(dnsProv.records) != 0 {
		t.Fatalf("expected TXT created & cleaned once, got created=%d cleaned=%d remaining=%v",
			dnsProv.createdCount, dnsProv.cleanedCount, dnsProv.records)
	}

	// Failure path still cleans up TXT record via defer
	mu.Lock()
	chalStatus = "pending"
	failValidation = true
	mu.Unlock()
	if _, err := mgr.IssueCertDNS01(context.Background(), "*.example.com", "", dnsProv, nil); err == nil {
		t.Fatalf("expected error on invalid challenge")
	}
	if dnsProv.createdCount != 2 || dnsProv.cleanedCount != 2 || len(dnsProv.records) != 0 {
		t.Fatalf("expected TXT cleaned on failure too, got created=%d cleaned=%d remaining=%v",
			dnsProv.createdCount, dnsProv.cleanedCount, dnsProv.records)
	}
}

func TestListCertsCachingAndInvalidation(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(200),
		Subject:      pkix.Name{CommonName: "cached.example.com"},
		DNSNames:     []string{"cached.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(30 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create self-signed cert: %v", err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	mgr := NewManager(t.TempDir(), "")
	if _, err := mgr.InstallCertPEM("cached.example.com", certPEM, keyPEM); err != nil {
		t.Fatalf("InstallCertPEM: %v", err)
	}
	first := mgr.ListCerts()
	if len(first) != 1 || first[0].Domain != "cached.example.com" {
		t.Fatalf("expected 1 cert on first ListCerts, got %+v", first)
	}

	// Remove cert file on disk: cached ListCerts still returns cached entry until InvalidateCache().
	certFile, _ := mgr.CertPaths("cached.example.com")
	if err := os.Remove(certFile); err != nil {
		t.Fatalf("remove certFile: %v", err)
	}
	second := mgr.ListCerts()
	if len(second) != 1 || second[0].Domain != "cached.example.com" {
		t.Fatalf("expected cached ListCerts hit without disk rescan, got %+v", second)
	}

	// Mutating returned slice must not corrupt cache.
	second[0].Domain = "mutated.example.com"
	third := mgr.ListCerts()
	if len(third) != 1 || third[0].Domain != "cached.example.com" {
		t.Fatalf("expected cache isolation on returned slice, got %+v", third)
	}

	mgr.InvalidateCache()
	if after := mgr.ListCerts(); len(after) != 0 {
		t.Fatalf("expected empty list after InvalidateCache and disk removal, got %+v", after)
	}

	// InstallCertPEM must invalidate cache immediately.
	if _, err := mgr.InstallCertPEM("fresh.example.com", certPEM, keyPEM); err != nil {
		t.Fatalf("InstallCertPEM fresh: %v", err)
	}
	if fresh := mgr.ListCerts(); len(fresh) != 1 || fresh[0].Domain != "fresh.example.com" {
		t.Fatalf("expected InstallCertPEM to invalidate cache, got %+v", fresh)
	}
}
