package app_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
)

func writeSelfSignedCertPair(t *testing.T, dir, prefix, cn string) (certPath, keyPath string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ECDSA key: %v", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatalf("generate serial: %v", err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(30 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{cn, "localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	certPath = filepath.Join(dir, prefix+"-cert.pem")
	keyPath = filepath.Join(dir, prefix+"-key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return certPath, keyPath
}

func newInsecureHTTPSClient(jar http.CookieJar) *http.Client {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	return &http.Client{
		Timeout:   5 * time.Second,
		Jar:       jar,
		Transport: tr,
	}
}

func dialPeerCN(t *testing.T, addr string) string {
	t.Helper()
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("tls.Dial %s: %v", addr, err)
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		t.Fatalf("expected peer certificate from %s", addr)
	}
	return certs[0].Subject.CommonName
}

func doJSONRequest(
	t *testing.T,
	client *http.Client,
	method string,
	url string,
	origin string,
	payload any,
) (int, map[string]any, []*http.Cookie) {
	t.Helper()
	var bodyReader *bytes.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		bodyReader = bytes.NewReader(raw)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, url, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Cookies()
}

func TestPanelTLSEnvValidationAutoReloadAndLock(t *testing.T) {
	certDir := t.TempDir()
	cert1, key1 := writeSelfSignedCertPair(t, certDir, "one", "env-one.example.com")
	cert2, key2 := writeSelfSignedCertPair(t, certDir, "two", "env-two.example.com")

	// 1. Single partial path fails fast.
	badPartial := app.New(app.Options{
		DataDir:     t.TempDir(),
		ListenAddr:  "127.0.0.1:0",
		TLSCertFile: cert1,
	})
	if err := badPartial.Start(context.Background()); err == nil {
		_ = badPartial.Shutdown(context.Background())
		t.Fatal("expected Start to fail when only TLSCertFile is provided")
	}

	// 2. Mismatched cert/key pair fails fast.
	badMismatch := app.New(app.Options{
		DataDir:     t.TempDir(),
		ListenAddr:  "127.0.0.1:0",
		TLSCertFile: cert1,
		TLSKeyFile:  key2,
	})
	if err := badMismatch.Start(context.Background()); err == nil {
		_ = badMismatch.Shutdown(context.Background())
		t.Fatal("expected Start to fail on mismatched cert/key pair")
	}

	// 3. Valid env TLS serves HTTPS, sets Secure cookie, locks WebUI edits, and hot-reloads on mtime change.
	instance := startTestApp(t, app.Options{
		ListenAddr:        "127.0.0.1:0",
		TLSCertFile:       cert1,
		TLSKeyFile:        key1,
		TLSReloadInterval: 20 * time.Millisecond,
	})
	if !strings.HasPrefix(instance.BaseURL(), "https://") {
		t.Fatalf("expected https:// BaseURL, got %q", instance.BaseURL())
	}

	jar, _ := cookiejar.New(nil)
	client := newInsecureHTTPSClient(jar)
	defer client.CloseIdleConnections()

	code, health, _ := doJSONRequest(t, client, http.MethodGet, instance.BaseURL()+"/api/health", "", nil)
	if code != http.StatusOK || health["status"] != "ok" {
		t.Fatalf("expected 200 ok from /api/health, got %d %+v", code, health)
	}

	loginCode, _, cookies := doJSONRequest(t, client, http.MethodPost, instance.BaseURL()+"/api/login", instance.BaseURL(), map[string]string{
		"password": "test-admin-password",
	})
	if loginCode != http.StatusOK {
		t.Fatalf("HTTPS login failed: %d", loginCode)
	}
	if len(cookies) == 0 || !cookies[0].Secure {
		t.Fatalf("expected Secure cookie on native HTTPS response, got %+v", cookies)
	}

	// Env-managed TLS rejects WebUI PUT with 409 Conflict.
	putCode, _, _ := doJSONRequest(t, client, http.MethodPut, instance.BaseURL()+"/api/system/tls", instance.BaseURL(), map[string]any{
		"enabled":  false,
		"certFile": cert2,
		"keyFile":  key2,
	})
	if putCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when env manages TLS, got %d", putCode)
	}

	addr := instance.Addr().String()
	if cn := dialPeerCN(t, addr); cn != "env-one.example.com" {
		t.Fatalf("expected initial CN env-one.example.com, got %q", cn)
	}

	// Replace cert1/key1 on disk with cert2/key2 and advance mtime to trigger automatic hot-reload.
	newCertBytes, _ := os.ReadFile(cert2)
	newKeyBytes, _ := os.ReadFile(key2)
	if err := os.WriteFile(cert1, newCertBytes, 0o644); err != nil {
		t.Fatalf("overwrite cert1: %v", err)
	}
	if err := os.WriteFile(key1, newKeyBytes, 0o600); err != nil {
		t.Fatalf("overwrite key1: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(cert1, future, future)
	_ = os.Chtimes(key1, future, future)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if dialPeerCN(t, addr) == "env-two.example.com" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if cn := dialPeerCN(t, addr); cn != "env-two.example.com" {
		t.Fatalf("expected auto-reloaded CN env-two.example.com, got %q", cn)
	}

	// Manual reload endpoint also succeeds.
	reloadCode, reloadBody, _ := doJSONRequest(t, client, http.MethodPost, instance.BaseURL()+"/api/system/tls/reload", instance.BaseURL(), map[string]any{})
	if reloadCode != http.StatusOK || reloadBody["success"] != true {
		t.Fatalf("manual reload failed: %d %+v", reloadCode, reloadBody)
	}
}

func TestPanelTLSLifecycleHTTPToHTTPSHotSwapAndBack(t *testing.T) {
	certDir := t.TempDir()
	cert1, key1 := writeSelfSignedCertPair(t, certDir, "p1", "panel1.example.com")
	cert2, key2 := writeSelfSignedCertPair(t, certDir, "p2", "panel2.example.com")

	instance := app.New(app.Options{
		DataDir:           t.TempDir(),
		ListenAddr:        "127.0.0.1:0",
		AdminPassword:     "test-admin-password",
		WorkerToken:       "test-worker-token",
		TLSReloadInterval: 20 * time.Millisecond,
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(ctx)
	}()

	addr := instance.Addr().String()
	httpBase := "http://" + addr
	httpsBase := "https://" + addr

	jar, _ := cookiejar.New(nil)
	client := newInsecureHTTPSClient(jar)
	defer client.CloseIdleConnections()

	// 1. Login over initial HTTP.
	loginCode, _, _ := doJSONRequest(t, client, http.MethodPost, httpBase+"/api/login", httpBase, map[string]string{
		"password": "test-admin-password",
	})
	if loginCode != http.StatusOK {
		t.Fatalf("HTTP login failed: %d", loginCode)
	}

	// 2. Test path validation endpoint.
	testFailCode, _, _ := doJSONRequest(t, client, http.MethodPost, httpBase+"/api/system/tls/test", httpBase, map[string]string{
		"certFile": filepath.Join(certDir, "missing.pem"),
		"keyFile":  key1,
	})
	if testFailCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing cert path, got %d", testFailCode)
	}

	testOKCode, testOKBody, _ := doJSONRequest(t, client, http.MethodPost, httpBase+"/api/system/tls/test", httpBase, map[string]string{
		"certFile": cert1,
		"keyFile":  key1,
	})
	if testOKCode != http.StatusOK {
		t.Fatalf("expected 200 on valid cert test, got %d %+v", testOKCode, testOKBody)
	}
	certInfo, _ := testOKBody["certInfo"].(map[string]any)
	if certInfo["subject"] != "panel1.example.com" {
		t.Fatalf("unexpected tested certInfo: %+v", certInfo)
	}

	// 3. Save enabled=true -> restartRequired=true while still serving HTTP.
	saveCode, saveBody, _ := doJSONRequest(t, client, http.MethodPut, httpBase+"/api/system/tls", httpBase, map[string]any{
		"enabled":  true,
		"certFile": cert1,
		"keyFile":  key1,
	})
	if saveCode != http.StatusOK || saveBody["restartRequired"] != true || saveBody["appliedImmediately"] != false {
		t.Fatalf("expected restartRequired=true when enabling TLS from HTTP, got %d %+v", saveCode, saveBody)
	}

	// 4. Trigger graceful in-process restart -> same port transitions from HTTP to HTTPS.
	restartCode, restartBody, _ := doJSONRequest(t, client, http.MethodPost, httpBase+"/api/system/restart", httpBase, map[string]any{})
	if restartCode != http.StatusOK || restartBody["restarting"] != true || restartBody["nextScheme"] != "https" {
		t.Fatalf("unexpected restart response: %d %+v", restartCode, restartBody)
	}

	client.CloseIdleConnections()
	deadline := time.Now().Add(4 * time.Second)
	var healthCode int
	for time.Now().Before(deadline) {
		resp, err := client.Get(httpsBase + "/api/health")
		if err == nil {
			healthCode = resp.StatusCode
			resp.Body.Close()
			if healthCode == http.StatusOK {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if healthCode != http.StatusOK {
		t.Fatalf("HTTPS endpoint did not come up on %s after restart", httpsBase)
	}
	if !strings.HasPrefix(instance.BaseURL(), "https://") {
		t.Fatalf("expected BaseURL to update to https://, got %q", instance.BaseURL())
	}
	if cn := dialPeerCN(t, addr); cn != "panel1.example.com" {
		t.Fatalf("expected panel1.example.com after restart, got %q", cn)
	}

	// 5. While on HTTPS, swap cert paths -> appliedImmediately=true WITHOUT restart.
	swapCode, swapBody, _ := doJSONRequest(t, client, http.MethodPut, httpsBase+"/api/system/tls", httpsBase, map[string]any{
		"enabled":  true,
		"certFile": cert2,
		"keyFile":  key2,
	})
	if swapCode != http.StatusOK || swapBody["appliedImmediately"] != true || swapBody["restartRequired"] != false {
		t.Fatalf("expected immediate hot-swap on HTTPS->HTTPS path change, got %d %+v", swapCode, swapBody)
	}
	if cn := dialPeerCN(t, addr); cn != "panel2.example.com" {
		t.Fatalf("expected panel2.example.com immediately after path hot-swap, got %q", cn)
	}

	// 6. Reset settings preserves panel_tls.
	resetCode, _, _ := doJSONRequest(t, client, http.MethodPost, httpsBase+"/api/settings/reset", httpsBase, map[string]any{})
	if resetCode != http.StatusOK {
		t.Fatalf("settings reset failed: %d", resetCode)
	}
	statusCode, statusBody, _ := doJSONRequest(t, client, http.MethodGet, httpsBase+"/api/system/tls", httpsBase, nil)
	if statusCode != http.StatusOK {
		t.Fatalf("GET /api/system/tls after reset failed: %d", statusCode)
	}
	tlsStatus, _ := statusBody["tls"].(map[string]any)
	if tlsStatus["enabled"] != true || tlsStatus["certFile"] != cert2 {
		t.Fatalf("expected ResetAll to preserve panel_tls, got %+v", tlsStatus)
	}

	// 7. Disable TLS and restart back to HTTP on the same port.
	offCode, offBody, _ := doJSONRequest(t, client, http.MethodPut, httpsBase+"/api/system/tls", httpsBase, map[string]any{
		"enabled":  false,
		"certFile": cert2,
		"keyFile":  key2,
	})
	if offCode != http.StatusOK || offBody["restartRequired"] != true {
		t.Fatalf("expected restartRequired=true when disabling TLS, got %d %+v", offCode, offBody)
	}

	backCode, backBody, _ := doJSONRequest(t, client, http.MethodPost, httpsBase+"/api/system/restart", httpsBase, map[string]any{})
	if backCode != http.StatusOK || backBody["nextScheme"] != "http" {
		t.Fatalf("unexpected restart-to-HTTP response: %d %+v", backCode, backBody)
	}

	client.CloseIdleConnections()
	deadline = time.Now().Add(4 * time.Second)
	healthCode = 0
	for time.Now().Before(deadline) {
		resp, err := client.Get(httpBase + "/api/health")
		if err == nil {
			healthCode = resp.StatusCode
			resp.Body.Close()
			if healthCode == http.StatusOK {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if healthCode != http.StatusOK {
		t.Fatalf("HTTP endpoint did not come back up on %s after restart", httpBase)
	}

	// 8. Clean shutdown returns nil on ServeErr().
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := instance.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown after restarts: %v", err)
	}
	select {
	case err := <-instance.ServeErr():
		if err != nil {
			t.Fatalf("expected nil ServeErr on shutdown after restarts, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ServeErr after Shutdown")
	}
}

func TestPanelTLSDesktopModeRefusal(t *testing.T) {
	instance := startTestApp(t, app.Options{
		Mode:         app.AppModeDesktop,
		ListenAddr:   "127.0.0.1:0",
		AuthMode:     app.AuthModeDual,
		DesktopToken: "desktop-test-token",
	})

	reqGet, _ := http.NewRequest(http.MethodGet, instance.BaseURL()+"/api/system/tls", nil)
	reqGet.Header.Set("Authorization", "Bearer desktop-test-token")
	respGet, err := http.DefaultClient.Do(reqGet)
	if err != nil {
		t.Fatalf("GET /api/system/tls: %v", err)
	}
	var getBody map[string]any
	_ = json.NewDecoder(respGet.Body).Decode(&getBody)
	respGet.Body.Close()
	tlsMap, _ := getBody["tls"].(map[string]any)
	if respGet.StatusCode != http.StatusOK || tlsMap["desktopMode"] != true || tlsMap["source"] != "desktop" {
		t.Fatalf("unexpected desktop TLS status: %d %+v", respGet.StatusCode, getBody)
	}

	reqPut, _ := http.NewRequest(http.MethodPut, instance.BaseURL()+"/api/system/tls", bytes.NewBufferString(`{"enabled":true,"certFile":"/a","keyFile":"/b"}`))
	reqPut.Header.Set("Authorization", "Bearer desktop-test-token")
	reqPut.Header.Set("Content-Type", "application/json")
	respPut, err := http.DefaultClient.Do(reqPut)
	if err != nil {
		t.Fatalf("PUT /api/system/tls: %v", err)
	}
	respPut.Body.Close()
	if respPut.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 in desktop mode for PUT /api/system/tls, got %d", respPut.StatusCode)
	}

	reqRestart, _ := http.NewRequest(http.MethodPost, instance.BaseURL()+"/api/system/restart", bytes.NewBufferString(`{}`))
	reqRestart.Header.Set("Authorization", "Bearer desktop-test-token")
	reqRestart.Header.Set("Content-Type", "application/json")
	respRestart, err := http.DefaultClient.Do(reqRestart)
	if err != nil {
		t.Fatalf("POST /api/system/restart: %v", err)
	}
	respRestart.Body.Close()
	if respRestart.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 in desktop mode for POST /api/system/restart, got %d", respRestart.StatusCode)
	}
}

func TestCertReloaderConcurrentGetCertificateAndSavePanelTLS(t *testing.T) {
	certDir := t.TempDir()
	cert1, key1 := writeSelfSignedCertPair(t, certDir, "c1", "concurrent1.example.com")
	cert2, key2 := writeSelfSignedCertPair(t, certDir, "c2", "concurrent2.example.com")

	// 1. Lock-free CertReloader GetCertificate vs concurrent ForceReload & SetPathsAndLoad.
	reloader, err := app.NewCertReloader(cert1, key1, 5*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("NewCertReloader: %v", err)
	}

	var readerWG sync.WaitGroup
	stopReaders := make(chan struct{})
	readerErrs := make(chan error, 32)
	for i := 0; i < 8; i++ {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			for {
				select {
				case <-stopReaders:
					return
				default:
				}
				cert, getErr := reloader.GetCertificate(&tls.ClientHelloInfo{})
				if getErr != nil {
					select {
					case readerErrs <- getErr:
					default:
					}
					return
				}
				if cert == nil || cert.Leaf == nil {
					select {
					case readerErrs <- os.ErrInvalid:
					default:
					}
					return
				}
				_, _, _, _, _ = reloader.Snapshot()
			}
		}()
	}

	for i := 0; i < 6; i++ {
		if _, err := reloader.ForceReload(); err != nil {
			close(stopReaders)
			readerWG.Wait()
			t.Fatalf("ForceReload iter %d: %v", i, err)
		}
		if i%2 == 0 {
			if _, err := reloader.SetPathsAndLoad(cert2, key2); err != nil {
				close(stopReaders)
				readerWG.Wait()
				t.Fatalf("SetPathsAndLoad(2) iter %d: %v", i, err)
			}
		} else {
			if _, err := reloader.SetPathsAndLoad(cert1, key1); err != nil {
				close(stopReaders)
				readerWG.Wait()
				t.Fatalf("SetPathsAndLoad(1) iter %d: %v", i, err)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := reloader.SetPathsAndLoad(cert2, key2); err != nil {
		close(stopReaders)
		readerWG.Wait()
		t.Fatalf("final SetPathsAndLoad: %v", err)
	}
	close(stopReaders)
	readerWG.Wait()
	select {
	case err := <-readerErrs:
		t.Fatalf("concurrent reader error: %v", err)
	default:
	}
	finalCert, err := reloader.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil || finalCert == nil || finalCert.Leaf == nil || finalCert.Leaf.Subject.CommonName != "concurrent2.example.com" {
		t.Fatalf("expected final CN concurrent2.example.com, got err=%v cert=%v", err, finalCert)
	}

	// 2. Concurrent HTTPS requests + SavePanelTLS hot-swap under MasterApp.
	instance := app.New(app.Options{
		DataDir:           t.TempDir(),
		ListenAddr:        "127.0.0.1:0",
		AdminPassword:     "test-admin-password",
		WorkerToken:       "test-worker-token",
		TLSReloadInterval: 15 * time.Millisecond,
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = instance.Shutdown(ctx)
	}()

	addr := instance.Addr().String()
	httpBase := "http://" + addr
	httpsBase := "https://" + addr
	jar, _ := cookiejar.New(nil)
	client := newInsecureHTTPSClient(jar)
	defer client.CloseIdleConnections()

	if code, _, _ := doJSONRequest(t, client, http.MethodPost, httpBase+"/api/login", httpBase, map[string]string{
		"password": "test-admin-password",
	}); code != http.StatusOK {
		t.Fatalf("login failed: %d", code)
	}
	if _, err := instance.SavePanelTLS(context.Background(), true, cert1, key1); err != nil {
		t.Fatalf("SavePanelTLS enable: %v", err)
	}
	if code, _, _ := doJSONRequest(t, client, http.MethodPost, httpBase+"/api/system/restart", httpBase, map[string]any{}); code != http.StatusOK {
		t.Fatalf("restart to HTTPS failed: %d", code)
	}

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		resp, reqErr := client.Get(httpsBase + "/api/health")
		if reqErr == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	var tlsWG sync.WaitGroup
	stopTLS := make(chan struct{})
	tlsErrs := make(chan error, 8)
	for i := 0; i < 4; i++ {
		tlsWG.Add(1)
		go func() {
			defer tlsWG.Done()
			c := newInsecureHTTPSClient(nil)
			defer c.CloseIdleConnections()
			for {
				select {
				case <-stopTLS:
					return
				default:
				}
				resp, reqErr := c.Get(httpsBase + "/api/health")
				if reqErr != nil {
					select {
					case tlsErrs <- reqErr:
					default:
					}
					return
				}
				resp.Body.Close()
			}
		}()
	}

	res, err := instance.SavePanelTLS(context.Background(), true, cert2, key2)
	if err != nil || !res.AppliedImmediately {
		close(stopTLS)
		tlsWG.Wait()
		t.Fatalf("SavePanelTLS hot-swap failed: res=%+v err=%v", res, err)
	}
	close(stopTLS)
	tlsWG.Wait()
	select {
	case err := <-tlsErrs:
		t.Fatalf("concurrent HTTPS request error during SavePanelTLS: %v", err)
	default:
	}

	if cn := dialPeerCN(t, addr); cn != "concurrent2.example.com" {
		t.Fatalf("expected peer CN concurrent2.example.com after concurrent SavePanelTLS, got %q", cn)
	}
}
