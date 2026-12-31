package acmedns

import (
	"context"
	"crypto"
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
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	store "github.com/wkwbk/MiHub/internal/certstore"
)

type mockDNS01Provider struct {
	mu                   sync.Mutex
	records              map[string][]string
	maxConcurrentPerFQDN map[string]int
	cleaned              []string
}

func (p *mockDNS01Provider) PresentTXT(_ context.Context, _ string, fqdn, value string) (func(context.Context) error, error) {
	p.mu.Lock()
	if p.records == nil {
		p.records = make(map[string][]string)
	}
	if p.maxConcurrentPerFQDN == nil {
		p.maxConcurrentPerFQDN = make(map[string]int)
	}
	p.records[fqdn] = append(p.records[fqdn], value)
	if len(p.records[fqdn]) > p.maxConcurrentPerFQDN[fqdn] {
		p.maxConcurrentPerFQDN[fqdn] = len(p.records[fqdn])
	}
	p.mu.Unlock()
	return func(context.Context) error {
		p.mu.Lock()
		vals := p.records[fqdn]
		for i, v := range vals {
			if v == value {
				vals = append(vals[:i], vals[i+1:]...)
				break
			}
		}
		if len(vals) == 0 {
			delete(p.records, fqdn)
		} else {
			p.records[fqdn] = vals
		}
		p.cleaned = append(p.cleaned, fqdn)
		p.mu.Unlock()
		return nil
	}, nil
}

func startMockDNS01ACMEServer(t *testing.T, dns *mockDNS01Provider) *httptest.Server {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	var mu sync.Mutex
	var issuedPEM []byte
	var nonceSeq atomic.Int64
	validDomains := make(map[string]bool)

	var baseURL string
	mux := http.NewServeMux()
	nextNonce := func(w http.ResponseWriter) {
		w.Header().Set("Replay-Nonce", "dns-nonce-"+string(rune('a'+nonceSeq.Add(1)%26)))
	}
	mux.HandleFunc("/directory", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"newNonce":   baseURL + "/nonce",
			"newAccount": baseURL + "/new-account",
			"newOrder":   baseURL + "/new-order",
		})
	})
	mux.HandleFunc("/nonce", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/new-account", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		w.Header().Set("Location", baseURL+"/acct/1")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"valid"}`))
	})
	var ordered []string
	mux.HandleFunc("/new-order", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		body, _ := io.ReadAll(r.Body)
		var env struct {
			Payload string `json:"payload"`
		}
		_ = json.Unmarshal(body, &env)
		raw, _ := base64.RawURLEncoding.DecodeString(env.Payload)
		var req struct {
			Identifiers []struct {
				Value string `json:"value"`
			} `json:"identifiers"`
		}
		_ = json.Unmarshal(raw, &req)
		mu.Lock()
		ordered = nil
		var authzURLs []string
		for _, id := range req.Identifiers {
			ordered = append(ordered, id.Value)
			authzURLs = append(authzURLs, baseURL+"/authz/"+id.Value)
		}
		mu.Unlock()
		w.Header().Set("Location", baseURL+"/order/1")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":         "pending",
			"authorizations": authzURLs,
			"finalize":       baseURL + "/finalize/1",
		})
	})
	mux.HandleFunc("/authz/", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		dom := r.URL.Path[len("/authz/"):]
		mu.Lock()
		status := "pending"
		if validDomains[dom] {
			status = "valid"
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":     status,
			"identifier": map[string]string{"type": "dns", "value": dom},
			"challenges": []map[string]string{{
				"type":  "dns-01",
				"url":   baseURL + "/chal/" + dom,
				"token": "tok-" + dom,
			}},
		})
	})
	mux.HandleFunc("/chal/", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		dom := r.URL.Path[len("/chal/"):]
		rec := RecordName(dom)
		dns.mu.Lock()
		vals := append([]string(nil), dns.records[rec]...)
		dns.mu.Unlock()
		if len(vals) > 0 {
			mu.Lock()
			validDomains[dom] = true
			mu.Unlock()
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "pending"})
	})
	mux.HandleFunc("/finalize/1", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		body, _ := io.ReadAll(r.Body)
		var env struct {
			Payload string `json:"payload"`
		}
		_ = json.Unmarshal(body, &env)
		raw, _ := base64.RawURLEncoding.DecodeString(env.Payload)
		var req struct {
			CSR string `json:"csr"`
		}
		_ = json.Unmarshal(raw, &req)
		csrDER, _ := base64.RawURLEncoding.DecodeString(req.CSR)
		csr, err := x509.ParseCertificateRequest(csrDER)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		domains := append([]string(nil), csr.DNSNames...)
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(200),
			Subject:      pkix.Name{CommonName: domains[0]},
			Issuer:       pkix.Name{CommonName: "Mock DNS CA"},
			DNSNames:     domains,
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(90 * 24 * time.Hour),
		}
		der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, csr.PublicKey.(crypto.PublicKey), caKey)
		issuedPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":      "valid",
			"certificate": baseURL + "/cert/1",
		})
	})
	mux.HandleFunc("/cert/1", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		mu.Lock()
		out := issuedPEM
		mu.Unlock()
		_, _ = w.Write(out)
	})

	srv := httptest.NewServer(mux)
	baseURL = srv.URL
	return srv
}

func TestBuiltinACMEDNS01WildcardAndCleanup(t *testing.T) {
	dns := &mockDNS01Provider{}
	acmeSrv := startMockDNS01ACMEServer(t, dns)
	defer acmeSrv.Close()

	st := store.New(t.TempDir())
	issuer := NewIssuer(st)
	issuer.DirectoryURL = acmeSrv.URL + "/directory"
	issuer.HTTPClient = acmeSrv.Client()
	issuer.DNSPropagationWait = -1

	info, err := issuer.IssueSAN(context.Background(), []string{"*.example.com", "example.com"}, "ops@example.com", dns, nil)
	if err != nil {
		t.Fatalf("IssueSAN: %v", err)
	}
	if info.Domain != "*.example.com" {
		t.Fatalf("expected primary wildcard domain, got %+v", info)
	}
	if !slices.Equal(info.DNSNames, []string{"*.example.com", "example.com"}) {
		t.Fatalf("unexpected SANs: %v", info.DNSNames)
	}
	dns.mu.Lock()
	remaining := len(dns.records)
	cleanedCount := len(dns.cleaned)
	maxConcurrent := dns.maxConcurrentPerFQDN["_acme-challenge.example.com"]
	dns.mu.Unlock()
	if maxConcurrent != 2 {
		t.Fatalf("expected 2 simultaneous TXT records on _acme-challenge.example.com for apex+wildcard, got %d", maxConcurrent)
	}
	if remaining != 0 || cleanedCount != 2 {
		t.Fatalf("expected 2 cleaned TXT records and 0 remaining, got remaining=%d cleaned=%d", remaining, cleanedCount)
	}
}

func TestDNS01PropagationPolling(t *testing.T) {
	st := store.New(t.TempDir())
	issuer := NewIssuer(st)
	issuer.DNSPropagationWait = 500 * time.Millisecond
	issuer.DNSPropagationInterval = 20 * time.Millisecond

	var calls atomic.Int32
	issuer.DNSLookupTXT = func(ctx context.Context, fqdn string) ([]string, error) {
		if calls.Add(1) < 3 {
			return []string{"stale-value"}, nil
		}
		return []string{"expected-val"}, nil
	}

	if err := issuer.waitForDNSPropagation(context.Background(), "_acme-challenge.example.com", "expected-val", func(string) {}); err != nil {
		t.Fatalf("waitForDNSPropagation failed: %v", err)
	}
	if calls.Load() < 3 {
		t.Fatalf("expected polling until 3rd lookup, got %d", calls.Load())
	}

	// Verify multi-value propagation waits until all simultaneous TXT values appear together.
	var multiCalls atomic.Int32
	issuer.DNSLookupTXT = func(ctx context.Context, fqdn string) ([]string, error) {
		if multiCalls.Add(1) < 2 {
			return []string{"val-apex"}, nil
		}
		return []string{"val-apex", "val-wild"}, nil
	}
	if err := issuer.waitForDNSPropagationAll(context.Background(), "_acme-challenge.example.com", []string{"val-apex", "val-wild"}, func(string) {}); err != nil {
		t.Fatalf("waitForDNSPropagationAll failed: %v", err)
	}
	if multiCalls.Load() < 2 {
		t.Fatalf("expected multi-value polling until 2nd lookup, got %d", multiCalls.Load())
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := issuer.waitForDNSPropagation(ctx, "_acme-challenge.example.com", "expected-val", func(string) {}); err == nil {
		t.Fatalf("expected context cancellation error")
	}
}
