package acmeproto

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestACMEPostRawJWSBadNonceRetry(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	var nonceSeq atomic.Int32
	var postCount atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/nonce", func(w http.ResponseWriter, r *http.Request) {
		n := nonceSeq.Add(1)
		w.Header().Set("Replay-Nonce", "n-"+string(rune('0'+n)))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/cert", func(w http.ResponseWriter, r *http.Request) {
		attempt := postCount.Add(1)
		w.Header().Set("Replay-Nonce", "n-next")
		if attempt == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"type":"urn:ietf:params:acme:error:badNonce"}`))
			return
		}
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = w.Write([]byte("-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := &Client{
		httpClient: srv.Client(),
		acctKey:    key,
		kid:        srv.URL + "/acct/1",
		dir: Directory{
			NewNonce: srv.URL + "/nonce",
		},
	}

	_, status, body, err := c.postRawJWS(context.Background(), srv.URL+"/cert")
	if err != nil {
		t.Fatalf("postRawJWS failed: %v", err)
	}
	if status != http.StatusOK || len(body) == 0 {
		t.Fatalf("unexpected response status=%d body=%q", status, string(body))
	}
	if postCount.Load() != 2 {
		t.Fatalf("expected exactly 2 POST attempts (1 badNonce + 1 retry), got %d", postCount.Load())
	}
}

func TestParseACMEErrorSingleLineAndClientFlag(t *testing.T) {
	body := []byte("{\n  \"type\": \"urn:ietf:params:acme:error:malformed\",\n  \"detail\": \"Error creating new order :: Domain name \\\"no.cusa.ijg.cc\\\" is redundant\\nwith a wildcard domain in the same request.\",\n  \"status\": 400\n}")
	err := parseACMEError(http.StatusBadRequest, "https://acme-v02.api.letsencrypt.org/acme/new-order", body)
	if !err.IsClientError() {
		t.Fatalf("expected IsClientError=true for 400")
	}
	msg := err.Error()
	if strings.Contains(msg, "\n") || strings.Contains(msg, "\r") {
		t.Fatalf("expected single-line error, got %q", msg)
	}
	if !strings.Contains(msg, "ACME HTTP 400 (malformed)") || !strings.Contains(msg, "no.cusa.ijg.cc") {
		t.Fatalf("unexpected formatted ACMEError: %q", msg)
	}
	if detail := err.ErrorDetail(); !strings.Contains(detail, "redundant with a wildcard domain") || strings.Contains(detail, "\n") {
		t.Fatalf("unexpected ErrorDetail: %q", detail)
	}

	srvErr := parseACMEError(http.StatusBadGateway, "https://acme.example/new-order", []byte("502\nBad Gateway"))
	if srvErr.IsClientError() {
		t.Fatalf("expected IsClientError=false for 502")
	}
	if strings.Contains(srvErr.Error(), "\n") {
		t.Fatalf("expected single-line non-JSON error, got %q", srvErr.Error())
	}
}
