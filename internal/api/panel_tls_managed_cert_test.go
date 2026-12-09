package api_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
)

func generatePanelTestCertPEM(t *testing.T, domain string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(909),
		Subject:      pkix.Name{CommonName: domain},
		DNSNames:     []string{domain},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(90 * 24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
}

func doCookieJSON(t *testing.T, client *http.Client, method, targetURL, origin string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, err := http.NewRequest(method, targetURL, &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Do(%s %s): %v", method, targetURL, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestPanelTLSMasterManagedCertReuseAndDeleteGuard(t *testing.T) {
	instance := app.New(app.Options{
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeCookie,
		WorkerToken:   "test-worker-token",
		AdminPassword: "test-admin-password",
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(ctx)
	})

	base := instance.BaseURL()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	defer client.CloseIdleConnections()

	code, _ := doCookieJSON(t, client, http.MethodPost, base+"/api/login", base, map[string]string{
		"password": "test-admin-password",
	})
	if code != http.StatusOK {
		t.Fatalf("login failed: %d", code)
	}

	// Upload a Master-managed cert via /api/agent/certs/upload
	certPEM, keyPEM := generatePanelTestCertPEM(t, "panel.example.com")
	upCode, upBody := doCookieJSON(t, client, http.MethodPost, base+"/api/agent/certs/upload", base, map[string]any{
		"domain":  "panel.example.com",
		"certPem": certPEM,
		"keyPem":  keyPEM,
	})
	if upCode != http.StatusCreated {
		t.Fatalf("upload managed cert failed: %d %+v", upCode, upBody)
	}

	// 1. GET /api/system/tls includes managedCerts
	getCode, getBody := doCookieJSON(t, client, http.MethodGet, base+"/api/system/tls", base, nil)
	if getCode != http.StatusOK {
		t.Fatalf("GET /api/system/tls failed: %d %+v", getCode, getBody)
	}
	certsRaw, _ := getBody["managedCerts"].([]any)
	if len(certsRaw) != 1 {
		t.Fatalf("expected 1 managedCert in GET /api/system/tls, got %+v", getBody)
	}

	// 2. POST /api/system/tls/test with managedCertDomain resolves cert on Master and returns certInfo
	testCode, testBody := doCookieJSON(t, client, http.MethodPost, base+"/api/system/tls/test", base, map[string]any{
		"managedCertDomain": "panel.example.com",
	})
	if testCode != http.StatusOK || testBody["certInfo"] == nil {
		t.Fatalf("POST /api/system/tls/test managedCertDomain failed: %d %+v", testCode, testBody)
	}

	// 3. PUT /api/system/tls with managedCertDomain saves Panel TLS
	saveCode, saveBody := doCookieJSON(t, client, http.MethodPut, base+"/api/system/tls", base, map[string]any{
		"enabled":           true,
		"managedCertDomain": "panel.example.com",
	})
	if saveCode != http.StatusOK || saveBody["restartRequired"] != true {
		t.Fatalf("PUT /api/system/tls failed: %d %+v", saveCode, saveBody)
	}

	// 4. DELETE /api/agent/certs/panel.example.com is blocked with 409 Conflict while Panel TLS references it
	delBlockedCode, delBlockedBody := doCookieJSON(t, client, http.MethodDelete, base+"/api/agent/certs/panel.example.com", base, nil)
	if delBlockedCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict deleting cert referenced by Panel TLS, got %d %+v", delBlockedCode, delBlockedBody)
	}

	// 5. Disable Panel TLS -> cert deletion now succeeds with 200 OK
	disableCode, disableBody := doCookieJSON(t, client, http.MethodPut, base+"/api/system/tls", base, map[string]any{
		"enabled":  false,
		"certFile": "",
		"keyFile":  "",
	})
	if disableCode != http.StatusOK {
		t.Fatalf("disable Panel TLS failed: %d %+v", disableCode, disableBody)
	}
	delOKCode, delOKBody := doCookieJSON(t, client, http.MethodDelete, base+"/api/agent/certs/panel.example.com", base, nil)
	if delOKCode != http.StatusOK {
		t.Fatalf("expected 200 deleting unreferenced cert, got %d %+v", delOKCode, delOKBody)
	}
}
