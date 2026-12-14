package acmeproto

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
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
