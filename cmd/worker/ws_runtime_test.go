package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/certmgr/acmehttp"
	"github.com/wkwbk/MiHub/internal/certstore"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/snimux"
	"github.com/wkwbk/MiHub/internal/agent/stats"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

func newTestWorkerRuntime(t *testing.T, cfg workerRuntimeConfig) *workerRuntime {
	t.Helper()
	tmp := t.TempDir()
	ringLog := sysmon.NewRingLog(100)
	ringLog.AppendLine("booted test worker")
	if cfg.XrayAPI == "" {
		cfg.XrayAPI = "127.0.0.1:10085"
	}
	if cfg.TelemetryInterval <= 0 {
		cfg.TelemetryInterval = 200 * time.Millisecond
	}
	if cfg.StatsInterval <= 0 {
		cfg.StatsInterval = 5 * time.Second
	}
	cfg.DryRun = true

	sup := newXraySupervisor("xray", filepath.Join(tmp, "xray-config.json"), cfg.XrayAPI, cfg.HTTPMasterBase, cfg.Token, true, ringLog)
	sbSup := newSingboxSupervisor("sing-box", filepath.Join(tmp, "singbox-config.json"), filepath.Join(tmp, "certs"), cfg.HTTPMasterBase, cfg.Token, true, ringLog)
	certStore := certstore.New(filepath.Join(tmp, "certs"))
	certIssuer := acmehttp.NewIssuer(certStore, ":0")
	return newWorkerRuntime(
		cfg,
		sup,
		sbSup,
		certStore,
		certIssuer,
		sysmon.NewSampler(),
		stats.NewDeltaBuffer(),
		stats.NewSingboxTracker("127.0.0.1:10086"),
		stats.NewOnlineTracker(60*time.Second),
		snimux.NewManager(ringLog),
		ringLog,
		func() {},
	)
}

func TestWorkerPullRuntimeSessionPushAckLogsAndReconnect(t *testing.T) {
	var connCount atomic.Int32
	ackCh := make(chan protocol.WorkerConfigAck, 4)
	cmdResCh := make(chan protocol.CommandResult, 4)
	logsCh := make(chan protocol.WorkerLogsUploadRequest, 4)
	regHashCh := make(chan string, 4)

	pullPush := protocol.WorkerConfigPush{
		XrayConfig: `{"inbounds":[],"outbounds":[{"protocol":"freedom","tag":"direct"}]}`,
	}
	pullPushHash := protocol.HashConfigPush(pullPush)
	pullPush.ConfigHash = pullPushHash

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/worker/ws" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer pull-tok" || r.Header.Get("X-MiHub-Worker-ID") != "wk-pull-rt" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(protocol.WSReadLimit)

		n := connCount.Add(1)
		ctx := r.Context()

		env, err := protocol.ReadWSMessage(ctx, conn)
		if err != nil || env.Type != protocol.WSMsgRegister {
			return
		}
		var reg protocol.WorkerRegisterRequest
		_ = json.Unmarshal(env.Payload, &reg)
		regHashCh <- reg.AppliedHash

		_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
			OK:         true,
			WorkerID:   reg.ID,
			ConfigHash: pullPushHash,
		})

		if n == 1 {
			_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigPush, pullPush)
			_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgCommand, protocol.WorkerCommand{
				ID:     "cmd-1",
				Action: "restart_xray",
			})
			_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRequestLogs, protocol.WorkerLogsRequest{Limit: 10})
		}

		var gotAck, gotCmd, gotLogs bool
		for {
			m, err := protocol.ReadWSMessage(ctx, conn)
			if err != nil {
				return
			}
			switch m.Type {
			case protocol.WSMsgConfigAck:
				var ack protocol.WorkerConfigAck
				if json.Unmarshal(m.Payload, &ack) == nil {
					ackCh <- ack
					gotAck = true
				}
			case protocol.WSMsgCommandResult:
				var res protocol.CommandResult
				if json.Unmarshal(m.Payload, &res) == nil {
					cmdResCh <- res
					gotCmd = true
				}
			case protocol.WSMsgLogs:
				var lg protocol.WorkerLogsUploadRequest
				if json.Unmarshal(m.Payload, &lg) == nil {
					logsCh <- lg
					gotLogs = true
				}
			}
			if n == 1 && gotAck && gotCmd && gotLogs {
				// Drop first connection to verify Worker automatically reconnects with AppliedHash=pullPushHash.
				return
			}
		}
	}))
	defer srv.Close()

	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		MasterURL:         srv.URL,
		HTTPMasterBase:    srv.URL,
		Token:             "pull-tok",
		WorkerID:          "wk-pull-rt",
		WorkerName:        "PullRuntime",
		PublicHost:        "1.2.3.4",
		TelemetryInterval: 100 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.startBackground(ctx)
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- rt.runPullLoop(ctx)
	}()

	select {
	case ack := <-ackCh:
		if !ack.OK || ack.AppliedHash != pullPushHash {
			t.Fatalf("unexpected config ack: %+v", ack)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for config_ack")
	}

	select {
	case res := <-cmdResCh:
		if !res.OK || res.Action != "restart_xray" {
			t.Fatalf("unexpected command result: %+v", res)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for command_result")
	}

	select {
	case lg := <-logsCh:
		if len(lg.Lines) == 0 {
			t.Fatal("expected non-empty logs upload")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for logs upload")
	}

	// Expect second connection reporting AppliedHash=pullPushHash after reconnect.
	var firstHash, secondHash string
	select {
	case firstHash = <-regHashCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first register")
	}
	select {
	case secondHash = <-regHashCh:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for reconnect register")
	}
	if firstHash != "" || secondHash != pullPushHash {
		t.Fatalf("expected AppliedHash '' -> %q across reconnect, got %q -> %q", pullPushHash, firstHash, secondHash)
	}

	cancel()
	rt.waitBackground()
	<-doneCh
}

func TestWorkerTelemetryRetainsDeltaOnSendFailure(t *testing.T) {
	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		WorkerID: "wk-delta",
		Token:    "tok",
	})
	rt.deltaBuf.Add(&protocol.TrafficReport{
		Users: map[string]protocol.TrafficCounter{"alice": {Up: 111, Down: 222}},
	})

	// Create a closed WS connection so runSession fails on initial sendTelemetry.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		_, _ = protocol.ReadWSMessage(r.Context(), conn)
		_ = protocol.WriteWSMessage(r.Context(), conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
			OK:         true,
			WorkerID:   "wk-delta",
			ConfigHash: "hash-delta-1",
		})
		// Close immediately before client sends telemetry.
		_ = conn.CloseNow()
	}))
	defer srv.Close()

	wsURL, _ := protocol.HTTPToWSURL(srv.URL, "", false)
	hc, _ := protocol.BuildWSHTTPClient("", true)
	conn, _, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{HTTPClient: hc})
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	_ = rt.runSession(context.Background(), conn, func() {
		// Close client-side conn deterministically before telemetry goroutine writes,
		// avoiding Linux loopback TCP send-buffer races where writing after peer FIN returns nil.
		_ = conn.CloseNow()
	})

	// Delta must still be preserved in deltaBuf after failed write.
	rem := rt.deltaBuf.Take()
	if rem == nil || rem.Users["alice"].Up != 111 || rem.Users["alice"].Down != 222 {
		t.Fatalf("expected unsent traffic delta retained on write failure, got %+v", rem)
	}
}

func TestWorkerListenServerAntiProbingConfigAndSessionReplace(t *testing.T) {
	tmp := t.TempDir()

	// Generate self-signed cert/key on disk to exercise TLS listen path as well.
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	keyDER, _ := x509.MarshalECPrivateKey(key)
	certPath := filepath.Join(tmp, "cert.pem")
	keyPath := filepath.Join(tmp, "key.pem")
	_ = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600)

	readyCh := make(chan string, 1)
	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		Token:             "listen-secret",
		WorkerID:          "wk-listen",
		WorkerName:        "ListenEdge",
		PublicHost:        "198.51.100.88",
		WSPath:            "/ws/secret-99",
		TLSCert:           certPath,
		TLSKey:            keyPath,
		TelemetryInterval: 200 * time.Millisecond,
	})
	rt.listenReadyCh = readyCh

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt.startBackground(ctx)
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- rt.runListenOnListener(ctx, ln)
	}()

	addr := <-readyCh
	httpsBase := "https://" + addr
	hc, _ := protocol.BuildWSHTTPClient("", true)

	// 1. Anti-probing: wrong path, non-WS GET, bad token ALL return plain 404.
	for _, probeURL := range []string{httpsBase + "/", httpsBase + "/ws/secret-99"} {
		resp, err := hc.Get(probeURL)
		if err != nil {
			t.Fatalf("probe GET %s failed: %v", probeURL, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 anti-probe for %s, got %d", probeURL, resp.StatusCode)
		}
	}

	if badConn, resp, err := websocket.Dial(ctx, "wss://"+addr+"/ws/wrong", &websocket.DialOptions{
		HTTPClient: hc,
		HTTPHeader: http.Header{"Authorization": {"Bearer listen-secret"}},
	}); err == nil {
		badConn.CloseNow()
		t.Fatal("expected 404 on wrong WS path")
	} else if resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on wrong WS path, got %v err=%v", resp, err)
	}

	if badConn, resp, err := websocket.Dial(ctx, "wss://"+addr+"/ws/secret-99", &websocket.DialOptions{
		HTTPClient: hc,
		HTTPHeader: http.Header{"Authorization": {"Bearer wrong-secret"}},
	}); err == nil {
		badConn.CloseNow()
		t.Fatal("expected 404 on wrong WS token")
	} else if resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on wrong WS token, got %v err=%v", resp, err)
	}

	// 2. Valid wss:// dial succeeds, receives register, handles config_push -> config_ack.
	conn1, _, err := websocket.Dial(ctx, "wss://"+addr+"/ws/secret-99", &websocket.DialOptions{
		HTTPClient: hc,
		HTTPHeader: http.Header{"Authorization": {"Bearer listen-secret"}},
	})
	if err != nil {
		t.Fatalf("valid wss dial failed: %v", err)
	}
	defer conn1.CloseNow()
	conn1.SetReadLimit(protocol.WSReadLimit)

	env, err := protocol.ReadWSMessage(ctx, conn1)
	if err != nil || env.Type != protocol.WSMsgRegister {
		t.Fatalf("expected register from listen worker, got %+v err=%v", env, err)
	}
	listenPush := protocol.WorkerConfigPush{
		XrayConfig: `{"inbounds":[],"outbounds":[{"protocol":"freedom","tag":"direct"}]}`,
	}
	listenHash := protocol.HashConfigPush(listenPush)
	listenPush.ConfigHash = listenHash

	if err := protocol.WriteWSMessage(ctx, conn1, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
		OK:         true,
		WorkerID:   "wk-listen",
		ConfigHash: listenHash,
	}); err != nil {
		t.Fatalf("write register_ack: %v", err)
	}
	if err := protocol.WriteWSMessage(ctx, conn1, protocol.WSMsgConfigPush, listenPush); err != nil {
		t.Fatalf("write config_push: %v", err)
	}

	gotConfigAck := false
	deadline := time.Now().Add(3 * time.Second)
	for !gotConfigAck && time.Now().Before(deadline) {
		m, err := protocol.ReadWSMessage(ctx, conn1)
		if err != nil {
			t.Fatalf("read from conn1 failed: %v", err)
		}
		if m.Type == protocol.WSMsgConfigAck {
			var ack protocol.WorkerConfigAck
			_ = json.Unmarshal(m.Payload, &ack)
			if ack.OK && ack.AppliedHash == listenHash {
				gotConfigAck = true
			}
		}
	}
	if !gotConfigAck {
		t.Fatal("expected config_ack for listenHash")
	}
	if cfgBytes, err := os.ReadFile(filepath.Join(filepath.Dir(rt.supervisor.configPath), "xray-config.json")); err != nil || !strings.Contains(string(cfgBytes), `"direct"`) {
		t.Fatalf("expected xray-config.json written on listen worker, err=%v", err)
	}

	// 3. Second Master connection replaces first session cleanly.
	conn2, _, err := websocket.Dial(ctx, "wss://"+addr+"/ws/secret-99", &websocket.DialOptions{
		HTTPClient: hc,
		HTTPHeader: http.Header{"Authorization": {"Bearer listen-secret"}},
	})
	if err != nil {
		t.Fatalf("second wss dial failed: %v", err)
	}
	defer conn2.CloseNow()
	conn2.SetReadLimit(protocol.WSReadLimit)

	env2, err := protocol.ReadWSMessage(ctx, conn2)
	if err != nil || env2.Type != protocol.WSMsgRegister {
		t.Fatalf("expected register on replacement session, got %+v err=%v", env2, err)
	}
	var reg2 protocol.WorkerRegisterRequest
	_ = json.Unmarshal(env2.Payload, &reg2)
	if reg2.AppliedHash != listenHash {
		t.Fatalf("expected replacement session to report AppliedHash=%q, got %q", listenHash, reg2.AppliedHash)
	}

	cancel()
	rt.waitBackground()
	if err := <-srvDone; err != nil {
		t.Fatalf("listen server returned error on shutdown: %v", err)
	}
}

func TestWorkerListenSelfSignedTLSZeroConfig(t *testing.T) {
	certsDir := t.TempDir()
	c1, k1, fp1, err := ensureSelfSignedWSCert(certsDir, "198.51.100.55")
	if err != nil {
		t.Fatalf("ensureSelfSignedWSCert 1: %v", err)
	}
	if fp1 == "" || c1 == "" || k1 == "" {
		t.Fatalf("expected non-empty self-signed cert paths & fingerprint")
	}
	// Second call reuses the exact same certificate.
	c2, k2, fp2, err := ensureSelfSignedWSCert(certsDir, "198.51.100.55")
	if err != nil {
		t.Fatalf("ensureSelfSignedWSCert 2: %v", err)
	}
	if fp1 != fp2 || c1 != c2 || k1 != k2 {
		t.Fatalf("expected self-signed cert to be reused: %s vs %s", fp1, fp2)
	}

	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		ListenAddr:    "127.0.0.1:0",
		WSPath:        "/ws/zero-cfg",
		Token:         "zero-cfg-token",
		WorkerID:      "wk-zero-cfg",
		WorkerName:    "ZeroCfg-Node",
		PublicHost:    "198.51.100.55",
		CertsDir:      certsDir,
		TLSSelfSigned: true,
	})
	rt.listenReadyCh = make(chan string, 1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rt.startBackground(ctx)

	srvDone := make(chan error, 1)
	go func() {
		srvDone <- rt.runListenServer(ctx)
	}()

	var addr string
	select {
	case addr = <-rt.listenReadyCh:
	case err := <-srvDone:
		t.Fatalf("listen server exited early: %v", err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for self-signed listen server")
	}

	hc, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		t.Fatalf("BuildWSHTTPClient: %v", err)
	}

	// Wrong path returns plain 404 over HTTPS.
	probeResp, err := hc.Get("https://" + addr + "/")
	if err != nil {
		t.Fatalf("https probe: %v", err)
	}
	_ = probeResp.Body.Close()
	if probeResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on wrong path, got %d", probeResp.StatusCode)
	}

	// Valid WSS dial succeeds with zero external cert setup.
	conn, _, err := websocket.Dial(ctx, "wss://"+addr+"/ws/zero-cfg", &websocket.DialOptions{
		HTTPClient: hc,
		HTTPHeader: http.Header{"Authorization": {"Bearer zero-cfg-token"}},
	})
	if err != nil {
		t.Fatalf("wss dial to self-signed worker failed: %v", err)
	}
	defer conn.CloseNow()

	env, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || env.Type != protocol.WSMsgRegister {
		t.Fatalf("expected register frame, got %+v err=%v", env, err)
	}

	cancel()
	rt.waitBackground()
	if err := <-srvDone; err != nil {
		t.Fatalf("listen server returned error on shutdown: %v", err)
	}
}

func generateTestSyncCertPEM(t *testing.T, domain string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(101),
		Subject:      pkix.Name{CommonName: domain},
		DNSNames:     []string{domain},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(48 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return string(certPEM), string(keyPEM)
}

func TestWorkerSyncCertClearsFailedConfigAndRetries(t *testing.T) {
	ackCh := make(chan protocol.WorkerConfigAck, 4)
	cmdResCh := make(chan protocol.CommandResult, 4)
	certPEM, keyPEM := generateTestSyncCertPEM(t, "retry.example.com")

	push2 := protocol.WorkerConfigPush{
		XrayConfig:    `{"inbounds":[]}`,
		SingboxConfig: `{"inbounds":[]}`,
	}
	hash2 := protocol.HashConfigPush(push2)
	push2.ConfigHash = hash2

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		env, err := protocol.ReadWSMessage(ctx, conn)
		if err != nil || env.Type != protocol.WSMsgRegister {
			return
		}
		_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
			OK:         true,
			WorkerID:   "wk-sync-retry",
			ConfigHash: hash2,
		})
		_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgCommand, protocol.WorkerCommand{
			ID:      "cmd-sync-retry",
			Action:  "sync_cert",
			Domain:  "retry.example.com",
			CertPEM: certPEM,
			KeyPEM:  keyPEM,
		})

		for {
			msg, rErr := protocol.ReadWSMessage(ctx, conn)
			if rErr != nil {
				return
			}
			switch msg.Type {
			case protocol.WSMsgConfigAck:
				var ack protocol.WorkerConfigAck
				_ = json.Unmarshal(msg.Payload, &ack)
				ackCh <- ack
			case protocol.WSMsgCommandResult:
				var res protocol.CommandResult
				_ = json.Unmarshal(msg.Payload, &res)
				cmdResCh <- res
			}
		}
	}))
	defer srv.Close()

	wsURL, _ := protocol.HTTPToWSURL(srv.URL, "/api/v1/worker/ws", true)
	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		MasterURL:      wsURL,
		HTTPMasterBase: srv.URL,
		Token:          "tok-retry",
		WorkerID:       "wk-sync-retry",
		WorkerName:     "SyncRetryNode",
	})
	rt.verMu.Lock()
	rt.syncPermanent = true
	rt.syncState = protocol.ConfigSyncStateFailed
	rt.syncTargetHash = hash2
	rt.desiredPush = &push2
	rt.desiredHash = hash2
	rt.verMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rt.startBackground(ctx)

	go func() {
		conn, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			return
		}
		_ = rt.runSession(ctx, conn, func() {})
		_ = conn.CloseNow()
	}()

	var gotCmdRes bool
	var gotAck bool
	for !gotCmdRes || !gotAck {
		select {
		case res := <-cmdResCh:
			if res.Action == "sync_cert" && res.OK {
				gotCmdRes = true
			}
		case ack := <-ackCh:
			if ack.ConfigHash == hash2 && ack.OK && ack.AppliedHash == hash2 {
				gotAck = true
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for sync_cert + retried config ack (gotCmdRes=%v gotAck=%v)", gotCmdRes, gotAck)
		}
	}

	cancel()
	rt.waitBackground()
}

func TestWorkerTelemetryAndKickUserOnlineIPsRaceSafe(t *testing.T) {
	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		WorkerID:   "wk-cow-race",
		WorkerName: "COWRaceNode",
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			rt.onlineIPsMu.Lock()
			rt.latestOnlineIPs = map[string][]string{
				"alice@example.com": {"1.1.1.1"},
				"bob@example.com":   {"2.2.2.2"},
			}
			rt.onlineIPsMu.Unlock()

			// Mirror kick_user COW deletion under onlineIPsMu.
			rt.onlineIPsMu.Lock()
			if rt.latestOnlineIPs != nil {
				if _, exists := rt.latestOnlineIPs["alice@example.com"]; exists {
					next := make(map[string][]string, len(rt.latestOnlineIPs)-1)
					for k, v := range rt.latestOnlineIPs {
						if k != "alice@example.com" {
							next[k] = v
						}
					}
					rt.latestOnlineIPs = next
				}
			}
			rt.onlineIPsMu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			select {
			case <-ctx.Done():
				return
			default:
			}
			req, _ := rt.buildTelemetryPayload()
			if _, err := json.Marshal(req); err != nil {
				t.Errorf("json.Marshal telemetry failed: %v", err)
				return
			}
		}
	}()
	wg.Wait()
}

func TestWorkerReconcilerTransientRetryAndManualRetry(t *testing.T) {
	ackCh := make(chan protocol.WorkerConfigAck, 16)
	cmdResCh := make(chan protocol.CommandResult, 4)
	var valAttempts atomic.Int32
	var allowV2 atomic.Bool

	push1 := protocol.WorkerConfigPush{
		XrayConfig: `{"mode":"ok","inbounds":[{"port":11111}]}`,
	}
	h1 := protocol.HashConfigPush(push1)
	push1.ConfigHash = h1

	push2 := protocol.WorkerConfigPush{
		XrayConfig: `{"mode":"ok","inbounds":[{"port":22222}]}`,
	}
	h2 := protocol.HashConfigPush(push2)
	push2.ConfigHash = h2

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()

		env, err := protocol.ReadWSMessage(ctx, conn)
		if err != nil || env.Type != protocol.WSMsgRegister {
			return
		}
		_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegisterAck, protocol.WorkerRegisterAck{
			OK:         true,
			WorkerID:   "wk-reconcile",
			ConfigHash: h2,
		})
		// 1. Push h1 (transient failure first, then auto-retry succeeds).
		_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigPush, push1)

		sentV2 := false
		sentRetryCmd := false
		for {
			msg, rErr := protocol.ReadWSMessage(ctx, conn)
			if rErr != nil {
				return
			}
			switch msg.Type {
			case protocol.WSMsgConfigAck:
				var ack protocol.WorkerConfigAck
				_ = json.Unmarshal(msg.Payload, &ack)
				ackCh <- ack
				if ack.ConfigHash == h1 && ack.OK && !sentV2 {
					sentV2 = true
					_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigPush, push2)
				} else if ack.ConfigHash == h2 && !ack.OK && !sentRetryCmd {
					sentRetryCmd = true
					allowV2.Store(true)
					_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgCommand, protocol.WorkerCommand{
						ID:     "cmd-retry-sync",
						Action: "retry_config_sync",
					})
				}
			case protocol.WSMsgCommandResult:
				var res protocol.CommandResult
				_ = json.Unmarshal(msg.Payload, &res)
				cmdResCh <- res
			}
		}
	}))
	defer srv.Close()

	tmp := t.TempDir()
	ringLog := sysmon.NewRingLog(100)
	sup := newXraySupervisor(os.Args[0], filepath.Join(tmp, "xray-config.json"), "127.0.0.1:10085", srv.URL, "tok", false, ringLog)
	sup.startupGrace = 50 * time.Millisecond
	sup.commandFn = makeHelperCommandFn(t)
	defer sup.Stop()
	sbSup := newSingboxSupervisor("sing-box", filepath.Join(tmp, "singbox-config.json"), filepath.Join(tmp, "certs"), srv.URL, "tok", true, ringLog)

	sup.validateFn = func(binPath, cfgPath string) error {
		n := valAttempts.Add(1)
		raw, _ := os.ReadFile(cfgPath)
		if strings.Contains(string(raw), "11111") {
			if n == 1 {
				return markTransientConfigError(context.DeadlineExceeded)
			}
			return nil
		}
		if strings.Contains(string(raw), "22222") && !allowV2.Load() {
			return os.ErrInvalid
		}
		return nil
	}

	wsURL, _ := protocol.HTTPToWSURL(srv.URL, "/api/v1/worker/ws", true)
	certStore := certstore.New(filepath.Join(tmp, "certs"))
	rt := newWorkerRuntime(
		workerRuntimeConfig{
			MasterURL:         wsURL,
			HTTPMasterBase:    srv.URL,
			Token:             "tok",
			WorkerID:          "wk-reconcile",
			WorkerName:        "ReconcileNode",
			DryRun:            true,
			TelemetryInterval: 100 * time.Millisecond,
			StatsInterval:     5 * time.Second,
			SyncRetryBase:     40 * time.Millisecond,
		},
		sup,
		sbSup,
		certStore,
		acmehttp.NewIssuer(certStore, ":0"),
		sysmon.NewSampler(),
		stats.NewDeltaBuffer(),
		stats.NewSingboxTracker("127.0.0.1:10086"),
		stats.NewOnlineTracker(60*time.Second),
		snimux.NewManager(ringLog),
		ringLog,
		func() {},
	)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rt.startBackground(ctx)
	go func() {
		conn, _, err := websocket.Dial(ctx, wsURL, nil)
		if err != nil {
			return
		}
		_ = rt.runSession(ctx, conn, func() {})
		_ = conn.CloseNow()
	}()

	var sawRetryingV1, sawSyncedV1, sawFailedV2, sawRetryCmdOK, sawSyncedV2 bool
	for !(sawRetryingV1 && sawSyncedV1 && sawFailedV2 && sawRetryCmdOK && sawSyncedV2) {
		select {
		case ack := <-ackCh:
			if ack.ConfigHash == h1 && !ack.OK && ack.ConfigSync != nil && ack.ConfigSync.State == protocol.ConfigSyncStateRetrying {
				sawRetryingV1 = true
			}
			if ack.ConfigHash == h1 && ack.OK && ack.ConfigSync != nil && ack.ConfigSync.State == protocol.ConfigSyncStateSynced {
				sawSyncedV1 = true
			}
			if ack.ConfigHash == h2 && !ack.OK && ack.ConfigSync != nil && ack.ConfigSync.State == protocol.ConfigSyncStateFailed {
				sawFailedV2 = true
				allowV2.Store(true)
			}
			if ack.ConfigHash == h2 && ack.OK && ack.AppliedHash == h2 && ack.ConfigSync != nil && ack.ConfigSync.State == protocol.ConfigSyncStateSynced {
				sawSyncedV2 = true
			}
		case res := <-cmdResCh:
			if res.Action == "retry_config_sync" && res.OK {
				sawRetryCmdOK = true
			}
		case <-ctx.Done():
			t.Fatalf("timed out (retryingV1=%v syncedV1=%v failedV2=%v retryCmd=%v syncedV2=%v)",
				sawRetryingV1, sawSyncedV1, sawFailedV2, sawRetryCmdOK, sawSyncedV2)
		}
	}

	cancel()
	rt.waitBackground()
}

func TestWorkerRestorePersistedState(t *testing.T) {
	dir := t.TempDir()
	xrayCfgPath := filepath.Join(dir, "xray-config.json")
	sbCfgPath := filepath.Join(dir, "singbox-config.json")
	certsDir := filepath.Join(dir, "certs")
	ringLog := sysmon.NewRingLog(50)

	newTestRT := func() *workerRuntime {
		sup := newXraySupervisor(os.Args[0], xrayCfgPath, "127.0.0.1:10085", "", "", false, ringLog)
		sup.startupGrace = 150 * time.Millisecond
		sup.commandFn = makeHelperCommandFn(t)
		sbSup := newSingboxSupervisor(os.Args[0], sbCfgPath, certsDir, "", "", false, ringLog)
		sbSup.startupGrace = 150 * time.Millisecond
		sbSup.commandFn = makeHelperCommandFn(t)
		certStore := certstore.New(certsDir)
		return newWorkerRuntime(
			workerRuntimeConfig{WorkerID: "wk-persist", WorkerName: "PersistNode", DryRun: false},
			sup, sbSup, certStore, acmehttp.NewIssuer(certStore, ":0"),
			sysmon.NewSampler(), stats.NewDeltaBuffer(), stats.NewSingboxTracker("127.0.0.1:10086"),
			stats.NewOnlineTracker(60*time.Second), snimux.NewManager(ringLog), ringLog, func() {},
		)
	}

	rt1 := newTestRT()
	defer rt1.supervisor.Stop()
	defer rt1.sbSupervisor.Stop()

	persistPush := protocol.WorkerConfigPush{
		XrayConfig: `{"mode":"ok","inbounds":[]}`,
	}
	persistHash := protocol.HashConfigPush(persistPush)
	persistPush.ConfigHash = persistHash

	ack := rt1.applyConfigPush(persistPush)
	if !ack.OK || ack.AppliedHash != persistHash {
		t.Fatalf("expected applyConfigPush OK, got %+v", ack)
	}
	rt1.supervisor.Stop()

	// New runtime restores persisted hash when on-disk config hash matches.
	rt2 := newTestRT()
	defer rt2.supervisor.Stop()
	defer rt2.sbSupervisor.Stop()
	rt2.restorePersistedState()
	if rt2.appliedHash != persistHash {
		t.Fatalf("expected restored appliedHash=%q, got %q", persistHash, rt2.appliedHash)
	}
	if running, _ := rt2.supervisor.Status(); !running {
		t.Fatal("expected restored xray supervisor to be running")
	}
	rt2.supervisor.Stop()

	// Tampered on-disk config must reject persisted state and fall back to empty appliedHash.
	if err := os.WriteFile(xrayCfgPath, []byte(`{"mode":"ok","tampered":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rt3 := newTestRT()
	defer rt3.supervisor.Stop()
	defer rt3.sbSupervisor.Stop()
	rt3.restorePersistedState()
	if rt3.appliedHash != "" {
		t.Fatalf("expected hash mismatch fallback to empty appliedHash, got %q", rt3.appliedHash)
	}
}

func TestWorkerListenModeFailClosedOnEmptyToken(t *testing.T) {
	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		Token:  "",
		WSPath: "/ws",
	})

	handler, stop := rt.buildListenHandler(context.Background())
	defer stop()

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/ws", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when worker token is empty, got %d", rec.Code)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	err = rt.runListenOnListener(context.Background(), ln)
	if err == nil || !strings.Contains(err.Error(), "non-empty token") {
		t.Fatalf("expected fail-closed empty token error, got %v", err)
	}
}

func TestWorkerCommandResultsBounded(t *testing.T) {
	rt := newTestWorkerRuntime(t, workerRuntimeConfig{Token: "tok"})
	total := maxPendingCommandResults + 20
	for i := 0; i < total; i++ {
		rt.recordResult(protocol.CommandResult{
			ID:      fmt.Sprintf("cmd-%03d", i),
			Action:  "restart_xray",
			OK:      true,
			Message: "ok",
		})
	}
	got := rt.takeResults()
	if len(got) != maxPendingCommandResults {
		t.Fatalf("expected %d bounded results, got %d", maxPendingCommandResults, len(got))
	}
	if got[0].ID != fmt.Sprintf("cmd-%03d", total-maxPendingCommandResults) || got[len(got)-1].ID != fmt.Sprintf("cmd-%03d", total-1) {
		t.Fatalf("expected most recent results retained, got first=%q last=%q", got[0].ID, got[len(got)-1].ID)
	}

	// restoreResults also enforces cap, keeping newest tail.
	rt.recordResult(protocol.CommandResult{ID: "newest"})
	rt.restoreResults(got)
	restored := rt.takeResults()
	if len(restored) != maxPendingCommandResults || restored[len(restored)-1].ID != "newest" {
		t.Fatalf("expected restoreResults to cap at %d with newest tail, got len=%d last=%q", maxPendingCommandResults, len(restored), restored[len(restored)-1].ID)
	}
}

func TestWorkerNetDiagAutoLoopAndTargetHotUpdate(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			_ = c.Close()
		}
	}()

	rt := newTestWorkerRuntime(t, workerRuntimeConfig{
		Token:                "tok",
		NetDiagInterval:      40 * time.Millisecond,
		NetDiagRouteInterval: 10 * time.Second,
	})
	rt.cfg.DryRun = false
	rt.applyNetDiagTargets([]protocol.NetDiagTarget{
		{Name: "Local", Carrier: "CT", Addr: ln.Addr().String()},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		rt.runNetDiagLoop(ctx)
	}()

	deadline := time.Now().Add(3 * time.Second)
	var seenFull, seenLatency bool
	for time.Now().Before(deadline) && (!seenFull || !seenLatency) {
		select {
		case <-rt.wakeNetDiagCh:
			if rep := rt.takeNetDiag(); rep != nil {
				if rep.Mode == "full" {
					seenFull = true
				} else if rep.Mode == "latency" {
					seenLatency = true
				}
			}
		case <-time.After(10 * time.Millisecond):
		}
	}
	if !seenFull || !seenLatency {
		cancel()
		<-done
		t.Fatalf("expected both initial full and subsequent latency probes, got seenFull=%v seenLatency=%v", seenFull, seenLatency)
	}

	// Updating targets triggers an immediate full re-probe.
	rt.applyNetDiagTargets([]protocol.NetDiagTarget{
		{Name: "Local2", Carrier: "CU", Addr: ln.Addr().String()},
	})
	seenUpdated := false
	deadline2 := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline2) && !seenUpdated {
		select {
		case <-rt.wakeNetDiagCh:
			if rep := rt.takeNetDiag(); rep != nil && rep.Mode == "full" && len(rep.Results) == 1 && rep.Results[0].Carrier == "CU" {
				seenUpdated = true
			}
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-done
	if !seenUpdated {
		t.Fatal("expected target update to trigger immediate full probe with CU")
	}
}

// Keep unused exec import satisfied if needed in future tests.
var _ = exec.Command
