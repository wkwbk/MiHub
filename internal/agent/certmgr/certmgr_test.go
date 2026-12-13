package certmgr

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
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

func TestCustomCertValidationParseDeleteAndSAN(t *testing.T) {
	keyA, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	keyB, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(301),
		Subject:      pkix.Name{CommonName: "example.com"},
		DNSNames:     []string{"example.com", "*.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(60 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &keyA.PublicKey, keyA)
	if err != nil {
		t.Fatalf("create self-signed cert: %v", err)
	}
	keyADER, _ := x509.MarshalECPrivateKey(keyA)
	keyBDER, _ := x509.MarshalECPrivateKey(keyB)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyAPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyADER})
	keyBPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBDER})

	primary, sans, err := ParsePrimaryDomainFromPEM(certPEM)
	if err != nil {
		t.Fatalf("ParsePrimaryDomainFromPEM failed: %v", err)
	}
	if primary != "example.com" || len(sans) != 2 || sans[0] != "example.com" || sans[1] != "*.example.com" {
		t.Fatalf("unexpected parsed domains: primary=%q sans=%v", primary, sans)
	}

	mgr := NewManager(t.TempDir(), "")
	if _, err := mgr.InstallCertPEM("example.com", certPEM, keyBPEM); err == nil {
		t.Fatalf("expected keypair mismatch error, got nil")
	}
	installed, err := mgr.InstallCertPEM("example.com", certPEM, keyAPEM)
	if err != nil {
		t.Fatalf("InstallCertPEM matching key failed: %v", err)
	}
	if len(installed.DNSNames) != 2 || installed.DNSNames[1] != "*.example.com" {
		t.Fatalf("expected DNSNames preserved in CertInfo, got %+v", installed.DNSNames)
	}

	if err := mgr.DeleteCert("example.com"); err != nil {
		t.Fatalf("DeleteCert failed: %v", err)
	}
	if remaining := mgr.ListCerts(); len(remaining) != 0 {
		t.Fatalf("expected empty certs after DeleteCert, got %+v", remaining)
	}

	// SAN issuance via DNS-01 across apex and wildcard identifiers
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(3),
		Subject:               pkix.Name{CommonName: "Mock SAN CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)

	dnsProv := &mockDNS01Provider{}
	var mu sync.Mutex
	authzStatus := map[string]string{
		"/authz/1": "pending",
		"/authz/2": "pending",
	}
	var issuedSANPEM []byte

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-san-1")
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
				"authorizations": []string{srv.URL + "/authz/1", srv.URL + "/authz/2"},
				"finalize":       srv.URL + "/order/1/finalize",
			})
		case "/authz/1", "/authz/2":
			mu.Lock()
			st := authzStatus[r.URL.Path]
			mu.Unlock()
			ident := "example.com"
			chalPath := "/chal/1"
			if r.URL.Path == "/authz/2" {
				ident = "*.example.com"
				chalPath = "/chal/2"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":     st,
				"identifier": map[string]string{"type": "dns", "value": ident},
				"challenges": []map[string]string{
					{"type": "dns-01", "url": srv.URL + chalPath, "token": "tok-" + ident, "status": st},
				},
			})
		case "/chal/1", "/chal/2":
			dnsProv.mu.Lock()
			val := dnsProv.records["_acme-challenge.example.com"]
			dnsProv.mu.Unlock()
			if val == "" {
				http.Error(w, "missing TXT", http.StatusBadRequest)
				return
			}
			mu.Lock()
			if r.URL.Path == "/chal/1" {
				authzStatus["/authz/1"] = "valid"
			} else {
				authzStatus["/authz/2"] = "valid"
			}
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
				SerialNumber: big.NewInt(100),
				Subject:      csr.Subject,
				DNSNames:     csr.DNSNames,
				NotBefore:    time.Now().Add(-time.Minute),
				NotAfter:     time.Now().Add(90 * 24 * time.Hour),
				KeyUsage:     x509.KeyUsageDigitalSignature,
			}
			leafDER, _ := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, csr.PublicKey, caKey)
			issuedSANPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":      "valid",
				"certificate": srv.URL + "/cert/1",
			})
		case "/cert/1":
			_, _ = w.Write(issuedSANPEM)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	sanMgr := NewManager(t.TempDir(), "")
	sanMgr.DirectoryURL = srv.URL + "/directory"
	sanMgr.HTTPClient = srv.Client()
	sanMgr.DNSPropagationWait = -1

	sanInfo, err := sanMgr.IssueCertDNS01SAN(context.Background(), []string{"example.com", "*.example.com", "example.com"}, "ops@example.com", dnsProv, nil)
	if err != nil {
		t.Fatalf("IssueCertDNS01SAN failed: %v", err)
	}
	if sanInfo.Domain != "example.com" || len(sanInfo.DNSNames) != 2 || sanInfo.DNSNames[1] != "*.example.com" {
		t.Fatalf("unexpected SAN cert info: %+v", sanInfo)
	}
	if dnsProv.createdCount != 2 || dnsProv.cleanedCount != 2 || len(dnsProv.records) != 0 {
		t.Fatalf("expected 2 TXT cycles cleaned, got created=%d cleaned=%d records=%v", dnsProv.createdCount, dnsProv.cleanedCount, dnsProv.records)
	}
}

func TestDNS01PropagationPolling(t *testing.T) {
	// 1. Succeeds quickly once TXT value appears on attempt 3
	mgr := NewManager(t.TempDir(), "")
	mgr.DNSPropagationWait = 2 * time.Second
	mgr.DNSPropagationInterval = 10 * time.Millisecond
	attempts := 0
	mgr.DNSLookupTXT = func(ctx context.Context, name string) ([]string, error) {
		attempts++
		if name != "_acme-challenge.example.com" {
			t.Fatalf("unexpected fqdn: %s", name)
		}
		if attempts < 3 {
			return []string{"stale-token"}, nil
		}
		return []string{"expected-txt-value"}, nil
	}
	var logs []string
	if err := mgr.waitForDNSPropagation(context.Background(), "_acme-challenge.example.com", "expected-txt-value", func(line string) {
		logs = append(logs, line)
	}); err != nil {
		t.Fatalf("expected propagation polling to succeed, got %v", err)
	}
	if attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "propagated in") {
		t.Fatalf("expected propagated log, got %v", logs)
	}

	// 2. Logs warning and proceeds without hard-failing on timeout
	timeoutMgr := NewManager(t.TempDir(), "")
	timeoutMgr.DNSPropagationWait = 45 * time.Millisecond
	timeoutMgr.DNSPropagationInterval = 10 * time.Millisecond
	timeoutMgr.DNSLookupTXT = func(ctx context.Context, name string) ([]string, error) {
		return nil, nil
	}
	var warnLogs []string
	if err := timeoutMgr.waitForDNSPropagation(context.Background(), "_acme-challenge.timeout.example.com", "missing", func(line string) {
		warnLogs = append(warnLogs, line)
	}); err != nil {
		t.Fatalf("expected timeout to proceed gracefully, got %v", err)
	}
	if !strings.Contains(strings.Join(warnLogs, "\n"), "not observed within") {
		t.Fatalf("expected timeout warning log, got %v", warnLogs)
	}

	// 3. Respects context cancellation promptly
	cancelMgr := NewManager(t.TempDir(), "")
	cancelMgr.DNSPropagationWait = 5 * time.Second
	cancelMgr.DNSPropagationInterval = 500 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	cancelMgr.DNSLookupTXT = func(ctx context.Context, name string) ([]string, error) {
		cancel()
		return nil, nil
	}
	err := cancelMgr.waitForDNSPropagation(ctx, "_acme-challenge.cancel.example.com", "never", func(string) {})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestInstallMasterManagedCertPEMAndRenewDueSkips(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	keyDER, _ := x509.MarshalECPrivateKey(key)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	makeCert := func(cn string) []byte {
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(501),
			Subject:      pkix.Name{CommonName: cn},
			DNSNames:     []string{cn},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(5 * 24 * time.Hour),
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatalf("CreateCertificate(%s): %v", cn, err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	}

	mgr := NewManager(t.TempDir(), "")
	mgr.ACMEBin = "/nonexistent-acme-bin"
	mgr.DirectoryURL = "http://127.0.0.1:1/bad-directory"

	if _, err := mgr.InstallMasterManagedCertPEM("managed.example.com", makeCert("managed.example.com"), keyPEM); err != nil {
		t.Fatalf("InstallMasterManagedCertPEM: %v", err)
	}
	if _, err := mgr.InstallCertPEM("*.wild.example.com", makeCert("*.wild.example.com"), keyPEM); err != nil {
		t.Fatalf("InstallCertPEM wildcard: %v", err)
	}
	if _, err := mgr.InstallCertPEM("local.example.com", makeCert("local.example.com"), keyPEM); err != nil {
		t.Fatalf("InstallCertPEM local: %v", err)
	}

	if !mgr.IsMasterManaged("managed.example.com") {
		t.Fatalf("expected managed.example.com marked as master-managed")
	}
	if !mgr.IsMasterManaged("*.wild.example.com") {
		t.Fatalf("expected wildcard cert treated as master-managed")
	}
	if mgr.IsMasterManaged("local.example.com") {
		t.Fatalf("expected local.example.com NOT marked as master-managed")
	}

	var logs []string
	renewed, errs := mgr.RenewDueCerts(context.Background(), 30, func(line string) {
		logs = append(logs, line)
	})
	if renewed != 0 {
		t.Fatalf("expected 0 renewed certs without ACME server, got %d", renewed)
	}
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "local.example.com") {
		t.Fatalf("expected only local.example.com to attempt HTTP-01 renewal and fail, got errs=%v", errs)
	}
	joinedLogs := strings.Join(logs, "\n")
	if !strings.Contains(joinedLogs, "managed.example.com") || !strings.Contains(joinedLogs, "*.wild.example.com") {
		t.Fatalf("expected skip logs for master-managed and wildcard certs, got:\n%s", joinedLogs)
	}
}

func TestACMEPostRawJWSBadNonceRetry(t *testing.T) {
	acctKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	var mu sync.Mutex
	certAttempts := 0
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/new-nonce":
			w.Header().Set("Replay-Nonce", "refreshed-nonce")
			w.WriteHeader(http.StatusNoContent)
		case "/cert":
			_, _ = io.ReadAll(r.Body)
			mu.Lock()
			certAttempts++
			attempt := certAttempts
			mu.Unlock()
			if attempt == 1 {
				w.Header().Set("Content-Type", "application/problem+json")
				w.Header().Set("Replay-Nonce", "retry-nonce-2")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"type":"urn:ietf:params:acme:error:badNonce","detail":"stale nonce"}`))
				return
			}
			w.Header().Set("Content-Type", "application/pem-certificate-chain")
			w.Header().Set("Replay-Nonce", "final-nonce-3")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("-----BEGIN CERTIFICATE-----\ntest-cert\n-----END CERTIFICATE-----\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ac := &acmeClient{
		httpClient: srv.Client(),
		acctKey:    acctKey,
		kid:        srv.URL + "/acct/1",
		nonce:      "stale-nonce-1",
		dir: acmeDirectory{
			NewNonce: srv.URL + "/new-nonce",
		},
	}

	_, status, body, err := ac.postRawJWS(context.Background(), srv.URL+"/cert")
	if err != nil {
		t.Fatalf("postRawJWS returned error after badNonce retry: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("expected HTTP 200 after badNonce retry, got %d (body=%s)", status, string(body))
	}
	if !strings.Contains(string(body), "BEGIN CERTIFICATE") {
		t.Fatalf("unexpected PEM body: %q", string(body))
	}
	if certAttempts != 2 {
		t.Fatalf("expected exactly 2 /cert attempts, got %d", certAttempts)
	}
	if ac.nonce != "final-nonce-3" {
		t.Fatalf("expected ac.nonce updated to final-nonce-3, got %q", ac.nonce)
	}
}

func TestNormalizeKeyTypeAndDetectCertKeyType(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", KeyTypeECDSAP256, false},
		{"  ", KeyTypeECDSAP256, false},
		{"ecdsa256", KeyTypeECDSAP256, false},
		{"ECDSA384", KeyTypeECDSAP384, false},
		{"rsa2048", KeyTypeRSA2048, false},
		{"rsa4096", "", true},
		{"ed25519", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeKeyType(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("NormalizeKeyType(%q) err=%v wantErr=%v", tc.in, err, tc.wantErr)
		}
		if got != tc.want {
			t.Fatalf("NormalizeKeyType(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if got := DetectCertKeyType(nil); got != "" {
		t.Fatalf("expected empty key type for nil cert, got %q", got)
	}
	k256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if got := DetectCertKeyType(&x509.Certificate{PublicKey: &k256.PublicKey}); got != "ecdsa256" {
		t.Fatalf("DetectCertKeyType P-256 = %q", got)
	}
	k384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if got := DetectCertKeyType(&x509.Certificate{PublicKey: &k384.PublicKey}); got != "ecdsa384" {
		t.Fatalf("DetectCertKeyType P-384 = %q", got)
	}
	kRSA2048, _ := rsa.GenerateKey(rand.Reader, 2048)
	if got := DetectCertKeyType(&x509.Certificate{PublicKey: &kRSA2048.PublicKey}); got != "rsa2048" {
		t.Fatalf("DetectCertKeyType RSA 2048 = %q", got)
	}
	kRSA4096, _ := rsa.GenerateKey(rand.Reader, 4096)
	if got := DetectCertKeyType(&x509.Certificate{PublicKey: &kRSA4096.PublicKey}); got != "rsa4096" {
		t.Fatalf("DetectCertKeyType RSA 4096 = %q", got)
	}
}

func TestBuiltinACMEKeyTypesAndRenewalPreservation(t *testing.T) {
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(7),
		Subject:               pkix.Name{CommonName: "Mock KeyType CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)

	dnsProv := &mockDNS01Provider{}
	var mu sync.Mutex
	var issuedCertPEM []byte
	var challengePort string
	var currentDomain string
	chalStatus := "pending"
	var notAfter time.Time
	setNotAfter := func(d time.Duration) {
		mu.Lock()
		notAfter = time.Now().Add(d)
		mu.Unlock()
	}
	setNotAfter(90 * 24 * time.Hour)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-kt-1")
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
			var reqJWS struct {
				Payload string `json:"payload"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqJWS)
			rawPay, _ := base64.RawURLEncoding.DecodeString(reqJWS.Payload)
			var orderReq struct {
				Identifiers []struct {
					Value string `json:"value"`
				} `json:"identifiers"`
			}
			_ = json.Unmarshal(rawPay, &orderReq)
			mu.Lock()
			chalStatus = "pending"
			if len(orderReq.Identifiers) > 0 {
				currentDomain = orderReq.Identifiers[0].Value
			}
			mu.Unlock()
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
			dom := currentDomain
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":     st,
				"identifier": map[string]string{"type": "dns", "value": dom},
				"challenges": []map[string]string{
					{"type": "dns-01", "url": srv.URL + "/chal/dns", "token": "tok-dns", "status": st},
					{"type": "http-01", "url": srv.URL + "/chal/http", "token": "tok-http", "status": st},
				},
			})
		case "/chal/dns":
			mu.Lock()
			dom := currentDomain
			mu.Unlock()
			dnsProv.mu.Lock()
			val := dnsProv.records["_acme-challenge."+dom]
			dnsProv.mu.Unlock()
			if val == "" {
				http.Error(w, "missing TXT", http.StatusBadRequest)
				return
			}
			mu.Lock()
			chalStatus = "valid"
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid"})
		case "/chal/http":
			resp, err := http.Get("http://127.0.0.1:" + challengePort + "/.well-known/acme-challenge/tok-http")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			_ = resp.Body.Close()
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
			if err := csr.CheckSignature(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			mu.Lock()
			exp := notAfter
			mu.Unlock()
			leafTmpl := &x509.Certificate{
				SerialNumber: big.NewInt(111),
				Subject:      csr.Subject,
				DNSNames:     csr.DNSNames,
				NotBefore:    time.Now().Add(-time.Minute),
				NotAfter:     exp,
				KeyUsage:     x509.KeyUsageDigitalSignature,
			}
			leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, csr.PublicKey, caKey)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			mu.Lock()
			issuedCertPEM = append(
				pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
				pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...,
			)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":      "valid",
				"certificate": srv.URL + "/cert/1",
			})
		case "/cert/1":
			mu.Lock()
			out := issuedCertPEM
			mu.Unlock()
			_, _ = w.Write(out)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	mgr := NewManager(t.TempDir(), "")
	mgr.DirectoryURL = srv.URL + "/directory"
	mgr.HTTPClient = srv.Client()
	mgr.DNSPropagationWait = -1

	for _, kt := range []string{KeyTypeECDSAP256, KeyTypeECDSAP384, KeyTypeRSA2048} {
		dom := kt + ".kt.example.com"
		if kt == KeyTypeECDSAP256 {
			dom = "kt.example.com"
		}
		info, err := mgr.IssueCertDNS01SANWithKeyType(context.Background(), []string{dom}, "ops@example.com", kt, dnsProv, nil)
		if err != nil {
			t.Fatalf("IssueCertDNS01SANWithKeyType(%s) failed: %v", kt, err)
		}
		if info.KeyType != kt {
			t.Fatalf("expected info.KeyType=%q, got %q", kt, info.KeyType)
		}
		pair, err := tls.LoadX509KeyPair(info.CertFile, info.KeyFile)
		if err != nil {
			t.Fatalf("LoadX509KeyPair(%s) failed: %v", kt, err)
		}
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			t.Fatalf("ParseCertificate(%s) failed: %v", kt, err)
		}
		if got := DetectCertKeyType(leaf); got != kt {
			t.Fatalf("leaf cert DetectCertKeyType = %q, want %q", got, kt)
		}
	}

	// HTTP-01 with RSA 2048, then ECDSA P-384 expiring cert + RenewDueCerts preservation
	challengePort = "28082"
	httpMgr := NewManager(t.TempDir(), "127.0.0.1:"+challengePort)
	httpMgr.ACMEBin = "__nonexistent_acme_sh__"
	httpMgr.DirectoryURL = srv.URL + "/directory"
	httpMgr.HTTPClient = srv.Client()

	rsaInfo, err := httpMgr.IssueWithKeyType(context.Background(), "rsa.example.com", "", KeyTypeRSA2048, nil)
	if err != nil {
		t.Fatalf("IssueWithKeyType(rsa2048) failed: %v", err)
	}
	if rsaInfo.KeyType != KeyTypeRSA2048 {
		t.Fatalf("expected rsaInfo.KeyType=rsa2048, got %q", rsaInfo.KeyType)
	}

	setNotAfter(5 * 24 * time.Hour)
	ec384Info, err := httpMgr.IssueWithKeyType(context.Background(), "ec384.example.com", "", KeyTypeECDSAP384, nil)
	if err != nil {
		t.Fatalf("IssueWithKeyType(ecdsa384) failed: %v", err)
	}
	if ec384Info.KeyType != KeyTypeECDSAP384 {
		t.Fatalf("expected ec384Info.KeyType=ecdsa384, got %q", ec384Info.KeyType)
	}

	setNotAfter(90 * 24 * time.Hour)
	renewed, errs := httpMgr.RenewDueCerts(context.Background(), 30, nil)
	if len(errs) != 0 || renewed != 1 {
		t.Fatalf("expected 1 renewed cert without errs, got renewed=%d errs=%v", renewed, errs)
	}
	afterRenew, err := httpMgr.ReadCertInfo("ec384.example.com")
	if err != nil {
		t.Fatalf("ReadCertInfo after renew: %v", err)
	}
	if afterRenew.KeyType != KeyTypeECDSAP384 || afterRenew.DaysLeft < 85 {
		t.Fatalf("expected renewed cert to preserve ecdsa384 and extend expiry, got %+v", afterRenew)
	}
}
