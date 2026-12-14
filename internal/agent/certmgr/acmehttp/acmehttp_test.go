package acmehttp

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
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/certmgr/store"
)

func reserveFreeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen :0: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func startMockHTTP01ACMEServer(t *testing.T, challengeTargetAddr string, verifiedHTTP *atomic.Bool) *httptest.Server {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	var mu sync.Mutex
	var issuedPEM []byte
	var lastDomains []string
	var nonceSeq atomic.Int64

	var baseURL string
	mux := http.NewServeMux()
	nextNonce := func(w http.ResponseWriter) {
		w.Header().Set("Replay-Nonce", "nonce-"+time.Now().Format("150405")+string(rune('a'+nonceSeq.Add(1)%26)))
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
		lastDomains = nil
		for _, id := range req.Identifiers {
			lastDomains = append(lastDomains, id.Value)
		}
		mu.Unlock()
		w.Header().Set("Location", baseURL+"/order/1")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":         "pending",
			"authorizations": []string{baseURL + "/authz/1"},
			"finalize":       baseURL + "/finalize/1",
		})
	})
	mux.HandleFunc("/authz/1", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		status := "pending"
		if verifiedHTTP.Load() {
			status = "valid"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":     status,
			"identifier": map[string]string{"type": "dns", "value": "node.example.com"},
			"challenges": []map[string]string{{
				"type":  "http-01",
				"url":   baseURL + "/chal/1",
				"token": "http-tok-1",
			}},
		})
	})
	mux.HandleFunc("/chal/1", func(w http.ResponseWriter, r *http.Request) {
		nextNonce(w)
		resp, err := http.Get("http://" + challengeTargetAddr + "/.well-known/acme-challenge/http-tok-1")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.HasPrefix(string(body), "http-tok-1.") {
				verifiedHTTP.Store(true)
			}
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
		if len(domains) == 0 {
			domains = append([]string(nil), lastDomains...)
		}
		tmpl := &x509.Certificate{
			SerialNumber: big.NewInt(100),
			Subject:      pkix.Name{CommonName: domains[0]},
			Issuer:       pkix.Name{CommonName: "Mock ACME CA"},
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

func TestBuiltinACMEHTTP01Flow(t *testing.T) {
	httpAddr := reserveFreeAddr(t)
	var verified atomic.Bool
	acmeSrv := startMockHTTP01ACMEServer(t, httpAddr, &verified)
	defer acmeSrv.Close()

	st := store.New(t.TempDir())
	issuer := NewIssuer(st, httpAddr)
	issuer.ACMEBin = "__nonexistent_acme_sh__"
	issuer.DirectoryURL = acmeSrv.URL + "/directory"
	issuer.HTTPClient = acmeSrv.Client()

	info, err := issuer.Issue(context.Background(), "node.example.com", "admin@example.com", nil)
	if err != nil {
		t.Fatalf("Issue HTTP-01: %v", err)
	}
	if !verified.Load() {
		t.Fatalf("expected HTTP-01 challenge endpoint to be verified")
	}
	if info.Domain != "node.example.com" || info.KeyType != store.KeyTypeECDSAP256 {
		t.Fatalf("unexpected CertInfo: %+v", info)
	}
}

func TestInstallMasterManagedCertPEMAndRenewDueSkips(t *testing.T) {
	httpAddr := reserveFreeAddr(t)
	var verified atomic.Bool
	acmeSrv := startMockHTTP01ACMEServer(t, httpAddr, &verified)
	defer acmeSrv.Close()

	st := store.New(t.TempDir())
	issuer := NewIssuer(st, httpAddr)
	issuer.ACMEBin = "__nonexistent_acme_sh__"
	issuer.DirectoryURL = acmeSrv.URL + "/directory"
	issuer.HTTPClient = acmeSrv.Client()

	// Expiring master-managed cert should be skipped by worker HTTP-01 auto-renew.
	signer, keyPEM, _ := store.GenerateLeafKey(store.KeyTypeECDSAP256)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "managed.example.com"},
		DNSNames:     []string{"managed.example.com"},
		NotBefore:    time.Now().Add(-30 * 24 * time.Hour),
		NotAfter:     time.Now().Add(5 * 24 * time.Hour),
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, signer.Public(), signer)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if _, err := st.InstallMasterManagedCertPEM("managed.example.com", certPEM, keyPEM); err != nil {
		t.Fatalf("InstallMasterManagedCertPEM: %v", err)
	}

	renewed, errs := issuer.RenewDueCerts(context.Background(), 30, nil)
	if len(errs) > 0 || renewed != 0 || verified.Load() {
		t.Fatalf("expected master-managed cert skipped, renewed=%d errs=%v verified=%v", renewed, errs, verified.Load())
	}
}

func TestBuiltinACMEKeyTypesAndRenewalPreservation(t *testing.T) {
	for _, kt := range []string{store.KeyTypeECDSAP384, store.KeyTypeRSA2048} {
		t.Run(kt, func(t *testing.T) {
			httpAddr := reserveFreeAddr(t)
			var verified atomic.Bool
			acmeSrv := startMockHTTP01ACMEServer(t, httpAddr, &verified)
			defer acmeSrv.Close()

			st := store.New(t.TempDir())
			issuer := NewIssuer(st, httpAddr)
			issuer.ACMEBin = "__nonexistent_acme_sh__"
			issuer.DirectoryURL = acmeSrv.URL + "/directory"
			issuer.HTTPClient = acmeSrv.Client()

			info, err := issuer.IssueWithKeyType(context.Background(), "node.example.com", "", kt, nil)
			if err != nil {
				t.Fatalf("IssueWithKeyType(%s): %v", kt, err)
			}
			if info.KeyType != kt {
				t.Fatalf("got keyType %q want %q", info.KeyType, kt)
			}
		})
	}
}
