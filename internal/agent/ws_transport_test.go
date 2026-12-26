package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestPullWorkerWSRealtimePushLifecycle(t *testing.T) {
	srv, err := NewMasterServer("pull-secret", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	workerMux := http.NewServeMux()
	srv.RegisterWorkerRoutes(workerMux)
	workerHTTP := httptest.NewServer(workerMux)
	defer workerHTTP.Close()

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Unauthorized token must fail WS upgrade with 401.
	if badConn, resp, badErr := dialTestWorkerWS(ctx, workerHTTP.URL, "wrong-tok", "wk-pull"); badErr == nil {
		badConn.CloseNow()
		t.Fatal("expected bad token WS dial to fail")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on bad WS token, got %v err=%v", resp, badErr)
	}

	// 2. Connect & register wk-pull.
	conn, _, err := dialTestWorkerWS(ctx, workerHTTP.URL, "pull-secret", "wk-pull")
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer conn.CloseNow()

	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:             "wk-pull",
		Name:           "Pull-Node",
		PublicHost:  "198.51.100.10",
		OS:          "linux",
		Arch:        "amd64",
		Version:     "1.0.0",
		AppliedHash: "",
		Cores:       map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true}},
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}

	env, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || env.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", env, err)
	}
	var regAck protocol.WorkerRegisterAck
	_ = json.Unmarshal(env.Payload, &regAck)
	if !regAck.OK || regAck.WorkerID != "wk-pull" || regAck.ConfigHash == "" {
		t.Fatalf("unexpected register_ack: %+v", regAck)
	}

	// Expect immediate initial config_push on connect since AppliedHash="" != desiredHash.
	env, err = protocol.ReadWSMessage(ctx, conn)
	if err != nil || env.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected initial config_push, got %+v err=%v", env, err)
	}
	var initPush protocol.WorkerConfigPush
	_ = json.Unmarshal(env.Payload, &initPush)
	if initPush.ConfigHash != regAck.ConfigHash {
		t.Fatalf("expected initPush hash %q == regAck %q", initPush.ConfigHash, regAck.ConfigHash)
	}
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ID:          "wk-pull",
		ConfigHash:  initPush.ConfigHash,
		AppliedHash: initPush.ConfigHash,
		OK:          true,
	}); err != nil {
		t.Fatalf("write init config_ack: %v", err)
	}

	// 3. Create inbound + bind enabled user via panel API -> Master pushes config_push immediately (<1s) without polling.
	ibBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "wk-pull",
		Remark:   "Pull-VLESS",
		Protocol: "vless",
		Port:     14443,
	})
	ibRec := httptest.NewRecorder()
	panelMux.ServeHTTP(ibRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(ibBody)))
	if ibRec.Code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %s", ibRec.Code, ibRec.Body.String())
	}

	en := true
	pullUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "pull-alice@example.com",
		Enable: &en,
	})
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	testBindUsersToAllInbounds(t, srv, pullUsr.ID)

	ibPushEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || ibPushEnv.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected config_push on active inbound+user bind, got %+v err=%v", ibPushEnv, err)
	}
	var pushInbound protocol.WorkerConfigPush
	_ = json.Unmarshal(ibPushEnv.Payload, &pushInbound)
	if pushInbound.ConfigHash == "" || pushInbound.ConfigHash == initPush.ConfigHash || !strings.Contains(pushInbound.XrayConfig, `"port": 14443`) {
		t.Fatalf("unexpected inbound pushed config: hash=%q %s", pushInbound.ConfigHash, pushInbound.XrayConfig)
	}
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ID:          "wk-pull",
		ConfigHash:  pushInbound.ConfigHash,
		AppliedHash: pushInbound.ConfigHash,
		OK:          true,
	}); err != nil {
		t.Fatalf("write config_ack after inbound+user bind: %v", err)
	}

	pullUsr2, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "pull-bob@example.com",
		Enable: &en,
	})
	if err != nil {
		t.Fatalf("create user 2 failed: %v", err)
	}
	testBindUsersToAllInbounds(t, srv, pullUsr.ID, pullUsr2.ID)

	pushEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || pushEnv.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected instant config_push after user 2 create, got %+v err=%v", pushEnv, err)
	}
	var push2 protocol.WorkerConfigPush
	_ = json.Unmarshal(pushEnv.Payload, &push2)
	if push2.ConfigHash == "" || push2.ConfigHash == pushInbound.ConfigHash || !strings.Contains(push2.XrayConfig, pullUsr2.EffectiveTelemetryKey()) {
		t.Fatalf("unexpected pushed config: hash=%q %s", push2.ConfigHash, push2.XrayConfig)
	}
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ID:          "wk-pull",
		ConfigHash:  push2.ConfigHash,
		AppliedHash: push2.ConfigHash,
		OK:          true,
	}); err != nil {
		t.Fatalf("write config_ack v2: %v", err)
	}

	// 4. Queue remote command -> Master pushes WSMsgCommand immediately, Worker replies WSMsgCommandResult.
	cmdRec := httptest.NewRecorder()
	panelMux.ServeHTTP(cmdRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/wk-pull/command", strings.NewReader(`{"action":"restart_xray"}`)))
	if cmdRec.Code != http.StatusOK {
		t.Fatalf("queue command failed: %d %s", cmdRec.Code, cmdRec.Body.String())
	}
	cmdEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || cmdEnv.Type != protocol.WSMsgCommand {
		t.Fatalf("expected instant WSMsgCommand, got %+v err=%v", cmdEnv, err)
	}
	var cmd protocol.WorkerCommand
	_ = json.Unmarshal(cmdEnv.Payload, &cmd)
	if cmd.Action != "restart_xray" {
		t.Fatalf("unexpected command: %+v", cmd)
	}
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgCommandResult, protocol.CommandResult{
		ID:         cmd.ID,
		Action:     cmd.Action,
		OK:         true,
		Message:    "xray restarted immediately",
		FinishedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("write command_result: %v", err)
	}

	// Verify /api/v1/workers shows online, wsConnected, appliedHash, and command result.
	deadline := time.Now().Add(2 * time.Second)
	for {
		listRec := httptest.NewRecorder()
		panelMux.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
		var listPayload struct {
			Workers []protocol.WorkerInfo `json:"workers"`
		}
		_ = json.Unmarshal(listRec.Body.Bytes(), &listPayload)
		if len(listPayload.Workers) == 1 &&
			listPayload.Workers[0].Online &&
			listPayload.Workers[0].WSConnected &&
			listPayload.Workers[0].AppliedHash == push2.ConfigHash &&
			listPayload.Workers[0].ConfigSync != nil &&
			listPayload.Workers[0].ConfigSync.State == protocol.ConfigSyncStateSynced &&
			listPayload.Workers[0].LastCommandResult != nil &&
			listPayload.Workers[0].LastCommandResult.Message == "xray restarted immediately" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("worker state did not converge in time: %+v", listPayload.Workers)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 5. Disconnecting WS immediately marks worker offline (via workerEverWS, not waiting 30s!).
	_ = conn.CloseNow()
	deadline = time.Now().Add(2 * time.Second)
	for {
		listRec := httptest.NewRecorder()
		panelMux.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
		var listPayload struct {
			Workers []protocol.WorkerInfo `json:"workers"`
		}
		_ = json.Unmarshal(listRec.Body.Bytes(), &listPayload)
		if len(listPayload.Workers) == 1 && !listPayload.Workers[0].Online && !listPayload.Workers[0].WSConnected {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected immediate offline status after WS disconnect, got %+v", listPayload.Workers)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type mockDialWorkerPeer struct {
	server       *httptest.Server
	wsPath       string
	token        string
	receivedPush chan protocol.WorkerConfigPush
	receivedCmd  chan protocol.WorkerCommand
	connectCount atomic.Int32
	activeMu     sync.Mutex
	activeConn   *websocket.Conn
}

func newMockDialWorkerPeer(t *testing.T, wsPath, token string, useTLS bool) *mockDialWorkerPeer {
	t.Helper()
	peer := &mockDialWorkerPeer{
		wsPath:       wsPath,
		token:        token,
		receivedPush: make(chan protocol.WorkerConfigPush, 8),
		receivedCmd:  make(chan protocol.WorkerCommand, 8),
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != peer.wsPath || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.NotFound(w, r)
			return
		}
		if peer.token != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if len(got) != len(peer.token) || subtle.ConstantTimeCompare([]byte(got), []byte(peer.token)) != 1 {
				http.NotFound(w, r)
				return
			}
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		conn.SetReadLimit(protocol.WSReadLimit)

		peer.activeMu.Lock()
		peer.activeConn = conn
		peer.activeMu.Unlock()
		peer.connectCount.Add(1)

		ctx := context.Background()
		if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
			ID:         "remote-raw-id",
			Name:       "RemoteIgnoredName",
			PublicHost: "198.51.100.77",
			OS:         "linux",
			Arch:       "amd64",
			Version:    "1.2.3",
			Cores:      map[string]protocol.CoreRuntimeStatus{"xray": {Installed: true}},
		}); err != nil {
			return
		}
		for {
			env, err := protocol.ReadWSMessage(ctx, conn)
			if err != nil {
				return
			}
			switch env.Type {
			case protocol.WSMsgConfigPush:
				var push protocol.WorkerConfigPush
				if json.Unmarshal(env.Payload, &push) == nil {
					peer.receivedPush <- push
					_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
						ConfigHash:  push.ConfigHash,
						AppliedHash: push.ConfigHash,
						OK:          true,
					})
				}
			case protocol.WSMsgCommand:
				var cmd protocol.WorkerCommand
				if json.Unmarshal(env.Payload, &cmd) == nil {
					peer.receivedCmd <- cmd
					_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgCommandResult, protocol.CommandResult{
						ID:         cmd.ID,
						Action:     cmd.Action,
						OK:         true,
						Message:    "dial cmd ok",
						FinishedAt: time.Now().UTC(),
					})
				}
			case protocol.WSMsgRequestLogs:
				_ = protocol.WriteWSMessage(ctx, conn, protocol.WSMsgLogs, protocol.WorkerLogsUploadRequest{
					Lines: []string{"dial log line 1", "dial log line 2"},
				})
			}
		}
	})
	if useTLS {
		srv := httptest.NewUnstartedServer(handler)
		certPEM, keyPEM := generateTestCertPEM(t, 24*time.Hour, "127.0.0.1")
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			t.Fatalf("X509KeyPair: %v", err)
		}
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
		srv.StartTLS()
		peer.server = srv
	} else {
		peer.server = httptest.NewServer(handler)
	}
	t.Cleanup(func() {
		peer.activeMu.Lock()
		c := peer.activeConn
		peer.activeMu.Unlock()
		if c != nil {
			_ = c.CloseNow()
		}
		peer.server.Close()
	})
	return peer
}

func startTestConnectProxy(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("proxy listen: %v", err)
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodConnect {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			hits.Add(1)
			dst, err := net.DialTimeout("tcp", r.Host, 5*time.Second)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			hj, ok := w.(http.Hijacker)
			if !ok {
				dst.Close()
				http.Error(w, "hijack unsupported", http.StatusInternalServerError)
				return
			}
			clientConn, brw, err := hj.Hijack()
			if err != nil {
				dst.Close()
				return
			}
			_, _ = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
			if brw.Reader.Buffered() > 0 {
				buf := make([]byte, brw.Reader.Buffered())
				n, _ := brw.Read(buf)
				if n > 0 {
					_, _ = dst.Write(buf[:n])
				}
			}
			go func() {
				defer dst.Close()
				defer clientConn.Close()
				_, _ = io.Copy(dst, clientConn)
			}()
			go func() {
				defer dst.Close()
				defer clientConn.Close()
				_, _ = io.Copy(clientConn, dst)
			}()
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://" + ln.Addr().String(), &hits
}

func TestDialWorkerWSEndToEndProxyTLSAndRestart(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewMasterServer("global-tok", "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	peer1 := newMockDialWorkerPeer(t, "/ws/secret-edge-1", "edge-secret-tok", true)
	proxyURL, proxyHits := startTestConnectProxy(t)

	// Verify anti-probing 404 on wrong path / wrong token on peer1.
	httpClient := peer1.server.Client()
	resp404, err := httpClient.Get(peer1.server.URL + "/ws/wrong")
	if err != nil {
		t.Fatalf("probe GET failed: %v", err)
	}
	resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 anti-probing response, got %d", resp404.StatusCode)
	}

	// 1. Create Dial worker via POST /api/v1/workers (over TLS + self-signed skip-verify + HTTP CONNECT proxy).
	wsEndpoint1 := strings.Replace(peer1.server.URL, "https://", "wss://", 1) + peer1.wsPath
	createBody, _ := json.Marshal(protocol.UpsertDialWorkerRequest{
		ID:              "dial-us-1",
		Name:            "US-Dial-Edge",
		Region:          "US",
		PublicHost:      "us.example.com",
		DialEndpoint:    wsEndpoint1,
		Token:           "edge-secret-tok",
		DialProxy:       proxyURL,
		DialInsecureTLS: true,
	})
	createRec := httptest.NewRecorder()
	panelMux.ServeHTTP(createRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers", bytes.NewReader(createBody)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/workers failed: %d %s", createRec.Code, createRec.Body.String())
	}

	// Master dials immediately and pushes initial config.
	var initDialHash string
	select {
	case p := <-peer1.receivedPush:
		if p.ConfigHash == "" {
			t.Fatalf("expected non-empty initial configHash push")
		}
		initDialHash = p.ConfigHash
	case <-time.After(4 * time.Second):
		t.Fatalf("timed out waiting for Master Dial connection & initial config push")
	}
	if proxyHits.Load() < 1 {
		t.Fatalf("expected Master Dial to traverse HTTP CONNECT proxy")
	}

	// Verify GET /api/v1/workers shows dial mode, online, wsConnected, and Master-configured Name (not remote-raw-id).
	deadline := time.Now().Add(2 * time.Second)
	for {
		listRec := httptest.NewRecorder()
		panelMux.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
		var listPayload struct {
			Workers []protocol.WorkerInfo `json:"workers"`
		}
		_ = json.Unmarshal(listRec.Body.Bytes(), &listPayload)
		if len(listPayload.Workers) == 1 &&
			listPayload.Workers[0].ID == "dial-us-1" &&
			listPayload.Workers[0].Name == "US-Dial-Edge" &&
			listPayload.Workers[0].ConnectionMode == "dial" &&
			listPayload.Workers[0].Online &&
			listPayload.Workers[0].WSConnected &&
			listPayload.Workers[0].AppliedHash == initDialHash {
			if strings.Contains(listRec.Body.String(), "edge-secret-tok") {
				t.Fatalf("token must be redacted from /api/v1/workers")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("dial worker did not settle: %+v", listPayload.Workers)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 2. Real-time inbound+user push + command + on-demand logs over Dial WS.
	ibBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "dial-us-1",
		Remark:   "US-Dial-VLESS",
		Protocol: "vless",
		Port:     20443,
	})
	ibRec := httptest.NewRecorder()
	panelMux.ServeHTTP(ibRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(ibBody)))
	if ibRec.Code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %s", ibRec.Code, ibRec.Body.String())
	}

	enDial := true
	dialUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "dial-alice@example.com",
		Enable: &enDial,
	})
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	testBindUsersToAllInbounds(t, srv, dialUsr.ID)

	var ibDialHash string
	select {
	case p := <-peer1.receivedPush:
		if p.ConfigHash == "" || p.ConfigHash == initDialHash || !strings.Contains(p.XrayConfig, `"port": 20443`) {
			t.Fatalf("unexpected inbound dial config push: %+v", p)
		}
		ibDialHash = p.ConfigHash
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for inbound+user config_push over Dial WS")
	}

	dialUsr2, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "dial-bob@example.com",
		Enable: &enDial,
	})
	if err != nil {
		t.Fatalf("create user 2 failed: %v", err)
	}
	testBindUsersToAllInbounds(t, srv, dialUsr.ID, dialUsr2.ID)
	select {
	case p := <-peer1.receivedPush:
		if p.ConfigHash == "" || p.ConfigHash == ibDialHash || !strings.Contains(p.XrayConfig, dialUsr2.EffectiveTelemetryKey()) {
			t.Fatalf("unexpected dial config push: %+v", p)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for user 2 config_push over Dial WS")
	}

	cmdRec := httptest.NewRecorder()
	panelMux.ServeHTTP(cmdRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/dial-us-1/command", strings.NewReader(`{"action":"restart_xray"}`)))
	if cmdRec.Code != http.StatusOK {
		t.Fatalf("command failed: %d", cmdRec.Code)
	}
	select {
	case c := <-peer1.receivedCmd:
		if c.Action != "restart_xray" {
			t.Fatalf("unexpected dial command: %+v", c)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for command over Dial WS")
	}

	logsRec := httptest.NewRecorder()
	panelMux.ServeHTTP(logsRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/dial-us-1/logs?refresh=1", nil))
	if logsRec.Code != http.StatusOK || !strings.Contains(logsRec.Body.String(), "dial log line 1") {
		t.Fatalf("expected on-demand dial logs, got %d %s", logsRec.Code, logsRec.Body.String())
	}

	// 3. Reconnect trigger & PUT endpoint switch to peer2.
	recRec := httptest.NewRecorder()
	panelMux.ServeHTTP(recRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/dial-us-1/reconnect", nil))
	if recRec.Code != http.StatusOK {
		t.Fatalf("reconnect failed: %d %s", recRec.Code, recRec.Body.String())
	}
	deadline = time.Now().Add(3 * time.Second)
	for peer1.connectCount.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("expected reconnect to bump peer1 connectCount to >=2, got %d", peer1.connectCount.Load())
		}
		time.Sleep(20 * time.Millisecond)
	}

	peer2 := newMockDialWorkerPeer(t, "/ws/edge-2", "tok-2", false)
	wsEndpoint2 := strings.Replace(peer2.server.URL, "http://", "ws://", 1) + peer2.wsPath
	updBody, _ := json.Marshal(map[string]any{
		"dialEndpoint": wsEndpoint2,
		"dialProxy":    "",
		"token":        "tok-2",
	})
	updRec := httptest.NewRecorder()
	panelMux.ServeHTTP(updRec, httptest.NewRequest(http.MethodPut, "/api/v1/workers/dial-us-1", bytes.NewReader(updBody)))
	if updRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/workers/dial-us-1 failed: %d %s", updRec.Code, updRec.Body.String())
	}
	deadline = time.Now().Add(3 * time.Second)
	for peer2.connectCount.Load() < 1 {
		if time.Now().After(deadline) {
			t.Fatalf("expected PUT update to dial peer2")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 4. Close Master and restart on same dataDir -> StartWatchers auto-dials peer2!
	_ = srv.Close()
	srv2, err := NewMasterServer("global-tok", "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer 2: %v", err)
	}
	defer srv2.Close()
	watchCtx, watchCancel := context.WithCancel(context.Background())
	defer watchCancel()
	srv2.StartWatchers(watchCtx)

	deadline = time.Now().Add(3 * time.Second)
	for peer2.connectCount.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("expected restarted Master StartWatchers to auto-dial persisted Dial worker, connectCount=%d", peer2.connectCount.Load())
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Consume bufio unused import check cleanly if needed
	_ = bufio.ErrBufferFull
}

func TestDeleteOnlinePullWorkerWithRevokeBlocksReconnectAndPersists(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewMasterServer("global-tok", "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}

	mux := http.NewServeMux()
	srv.RegisterWorkerRoutes(mux)
	srv.registerPanelHandlers(mux, nil)
	ts := httptest.NewServer(mux)

	wsURL, err := protocol.HTTPToWSURL(ts.URL, "/api/v1/worker/ws", true)
	if err != nil {
		t.Fatalf("HTTPToWSURL: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. Connect Pull worker "wk-rev" via WS.
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":     {"Bearer global-tok"},
			"X-MiHub-Worker-ID": {"wk-rev"},
		},
	})
	if err != nil {
		t.Fatalf("initial WS dial failed: %v", err)
	}
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-rev",
		Name:       "Revoke-Test-Node",
		PublicHost: "198.51.100.99",
		Version:    "1.3.0-rc.2",
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}
	ackEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || ackEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", ackEnv, err)
	}

	// 2. Delete online Pull worker with ?revoke=1 -> active WS session must be kicked immediately.
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/workers/wk-rev?revoke=1", nil)
	delResp, err := ts.Client().Do(delReq)
	if err != nil {
		t.Fatalf("DELETE /api/v1/workers/wk-rev?revoke=1: %v", err)
	}
	var delBody map[string]any
	_ = json.NewDecoder(delResp.Body).Decode(&delBody)
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK || delBody["revoked"] != true {
		t.Fatalf("expected 200 revoked=true, got %d %+v", delResp.StatusCode, delBody)
	}

	kicked := false
	for !kicked {
		env, err := protocol.ReadWSMessage(ctx, conn)
		if err != nil {
			kicked = true
			break
		}
		if env.Type != protocol.WSMsgConfigPush {
			t.Fatalf("unexpected frame before kick: %+v", env)
		}
	}
	_ = conn.CloseNow()

	// 3. Reconnecting with X-MiHub-Worker-ID: wk-rev must be rejected with 403 Forbidden.
	badConn, badResp, dialErr := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":     {"Bearer global-tok"},
			"X-MiHub-Worker-ID": {"wk-rev"},
		},
	})
	if dialErr == nil {
		_ = badConn.CloseNow()
		t.Fatalf("expected revoked worker WS dial with header to fail")
	}
	if badResp == nil || badResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for revoked worker header, got resp=%v err=%v", badResp, dialErr)
	}

	// 4. Reconnecting without X-MiHub-Worker-ID header must be rejected on register frame.
	noHdrConn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": {"Bearer global-tok"},
		},
	})
	if err != nil {
		t.Fatalf("dial without header unexpectedly failed: %v", err)
	}
	_ = protocol.WriteWSMessage(ctx, noHdrConn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-rev",
		Name:       "Revoke-Test-Node",
		PublicHost: "198.51.100.99",
	})
	rejEnv, err := protocol.ReadWSMessage(ctx, noHdrConn)
	if err != nil || rejEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected rejection register_ack, got %+v err=%v", rejEnv, err)
	}
	var rejAck protocol.WorkerRegisterAck
	_ = json.Unmarshal(rejEnv.Payload, &rejAck)
	if rejAck.OK || !strings.Contains(rejAck.Error, "revoked") {
		t.Fatalf("expected ok=false revoked error, got %+v", rejAck)
	}
	_ = noHdrConn.CloseNow()

	// 5. Restart Master against same SQLite dataDir -> revocation persists across restarts!
	ts.Close()
	_ = srv.Close()

	srv2, err := NewMasterServer("global-tok", "", dataDir)
	if err != nil {
		t.Fatalf("NewMasterServer 2: %v", err)
	}
	defer srv2.Close()
	mux2 := http.NewServeMux()
	srv2.RegisterWorkerRoutes(mux2)
	srv2.registerPanelHandlers(mux2, nil)
	ts2 := httptest.NewServer(mux2)
	defer ts2.Close()

	wsURL2, _ := protocol.HTTPToWSURL(ts2.URL, "/api/v1/worker/ws", true)
	_, badResp2, dialErr2 := websocket.Dial(ctx, wsURL2, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":     {"Bearer global-tok"},
			"X-MiHub-Worker-ID": {"wk-rev"},
		},
	})
	if dialErr2 == nil || badResp2 == nil || badResp2.StatusCode != http.StatusForbidden {
		t.Fatalf("expected persisted 403 revocation after restart, got resp=%v err=%v", badResp2, dialErr2)
	}

	// 6. DELETE /api/v1/workers/wk-rev/revoke clears revocation and allows reconnection.
	unrevReq, _ := http.NewRequest(http.MethodDelete, ts2.URL+"/api/v1/workers/wk-rev/revoke", nil)
	unrevResp, err := ts2.Client().Do(unrevReq)
	if err != nil {
		t.Fatalf("DELETE /api/v1/workers/wk-rev/revoke: %v", err)
	}
	_ = unrevResp.Body.Close()
	if unrevResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on unrevoke, got %d", unrevResp.StatusCode)
	}

	okConn, _, err := websocket.Dial(ctx, wsURL2, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization":     {"Bearer global-tok"},
			"X-MiHub-Worker-ID": {"wk-rev"},
		},
	})
	if err != nil {
		t.Fatalf("expected unrevoked worker to dial again, got %v", err)
	}
	_ = okConn.CloseNow()
}

func TestConfigSyncOrthogonalToLastErrorAndRetryCommand(t *testing.T) {
	srv, err := NewMasterServer("sync-secret", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	workerMux := http.NewServeMux()
	srv.RegisterWorkerRoutes(workerMux)
	workerHTTP := httptest.NewServer(workerMux)
	defer workerHTTP.Close()

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, _, err := dialTestWorkerWS(ctx, workerHTTP.URL, "sync-secret", "wk-sync-ortho")
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer conn.CloseNow()

	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-sync-ortho",
		Name:       "SyncOrtho",
		PublicHost: "198.51.100.22",
		Version:    "1.6.0",
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}
	regEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || regEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", regEnv, err)
	}
	pushEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || pushEnv.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected config_push, got %+v err=%v", pushEnv, err)
	}
	var push protocol.WorkerConfigPush
	if err := json.Unmarshal(pushEnv.Payload, &push); err != nil || push.ConfigHash == "" {
		t.Fatalf("unmarshal config_push: %v hash=%q", err, push.ConfigHash)
	}

	retryingSync := &protocol.ConfigSyncStatus{
		State:      protocol.ConfigSyncStateRetrying,
		TargetHash: push.ConfigHash,
		Error:      "xray config validation timed out after 30s",
		Attempt:    1,
	}
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ConfigHash:  push.ConfigHash,
		AppliedHash: "",
		ConfigSync:  retryingSync,
		OK:          false,
		Error:       retryingSync.Error,
	}); err != nil {
		t.Fatalf("write retrying config_ack: %v", err)
	}

	// Empty LastError heartbeat must NOT overwrite ConfigSync, and core LastError must remain orthogonal.
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgTelemetry, protocol.WorkerHeartbeatRequest{
		ID:          "wk-sync-ortho",
		AppliedHash: "",
		ConfigSync:  retryingSync,
		LastError:   "core crashed",
	}); err != nil {
		t.Fatalf("write telemetry: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		srv.mu.RLock()
		wk := srv.state.Workers["wk-sync-ortho"]
		var syncState protocol.ConfigSyncState
		var syncErr, lastErr string
		if wk != nil {
			lastErr = wk.LastError
			if wk.ConfigSync != nil {
				syncState = wk.ConfigSync.State
				syncErr = wk.ConfigSync.Error
			}
		}
		srv.mu.RUnlock()
		if syncState == protocol.ConfigSyncStateRetrying && syncErr == retryingSync.Error && lastErr == "core crashed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected orthogonal ConfigSync and LastError, got sync=(%s,%q) lastErr=%q", syncState, syncErr, lastErr)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// POST /api/v1/workers/{id}/command accepts retry_config_sync and pushes it over WS.
	cmdRec := httptest.NewRecorder()
	panelMux.ServeHTTP(cmdRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/wk-sync-ortho/command", strings.NewReader(`{"action":"retry_config_sync"}`)))
	if cmdRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for retry_config_sync command, got %d %s", cmdRec.Code, cmdRec.Body.String())
	}

	var sawRetryCmd bool
	for !sawRetryCmd {
		env, rErr := protocol.ReadWSMessage(ctx, conn)
		if rErr != nil {
			t.Fatalf("read WS message waiting for retry_config_sync: %v", rErr)
		}
		if env.Type == protocol.WSMsgCommand {
			var cmd protocol.WorkerCommand
			if json.Unmarshal(env.Payload, &cmd) == nil && cmd.Action == "retry_config_sync" {
				sawRetryCmd = true
			}
		}
	}

	// Successful config_ack updates ConfigSync to synced without clobbering core LastError.
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ConfigHash:  push.ConfigHash,
		AppliedHash: push.ConfigHash,
		ConfigSync: &protocol.ConfigSyncStatus{
			State:      protocol.ConfigSyncStateSynced,
			TargetHash: push.ConfigHash,
		},
		OK: true,
	}); err != nil {
		t.Fatalf("write synced config_ack: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		srv.mu.RLock()
		wk := srv.state.Workers["wk-sync-ortho"]
		var syncState protocol.ConfigSyncState
		var applied string
		var lastErr string
		if wk != nil {
			applied = wk.AppliedHash
			lastErr = wk.LastError
			if wk.ConfigSync != nil {
				syncState = wk.ConfigSync.State
			}
		}
		srv.mu.RUnlock()
		if applied == push.ConfigHash && syncState == protocol.ConfigSyncStateSynced && lastErr == "core crashed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected synced ConfigSync and preserved LastError, got applied=%q state=%s lastErr=%q", applied, syncState, lastErr)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestSelfHealingReconcilesStaleAppliedHashOnConnect(t *testing.T) {
	srv, err := NewMasterServer("heal-secret", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	mux := http.NewServeMux()
	srv.RegisterWorkerRoutes(mux)
	workerHTTP := httptest.NewServer(mux)
	defer workerHTTP.Close()

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, _, err := dialTestWorkerWS(ctx, workerHTTP.URL, "heal-secret", "wk-heal")
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer conn.CloseNow()

	// Worker reports a stale/mismatched appliedHash (the content-hash replacement for stuck v2/v2).
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:          "wk-heal",
		Name:        "HealNode",
		PublicHost:  "198.51.100.31",
		Version:     "1.7.4",
		AppliedHash: "deadbeef00000000",
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}

	regEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || regEnv.Type != protocol.WSMsgRegisterAck {
		t.Fatalf("expected register_ack, got %+v err=%v", regEnv, err)
	}
	var regAck protocol.WorkerRegisterAck
	_ = json.Unmarshal(regEnv.Payload, &regAck)
	if !regAck.OK || regAck.ConfigHash == "" || regAck.ConfigHash == "deadbeef00000000" {
		t.Fatalf("unexpected register_ack: %+v", regAck)
	}

	// Master must immediately push desired config and report syncing before ACK.
	pushEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || pushEnv.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected self-healing config_push, got %+v err=%v", pushEnv, err)
	}
	var push protocol.WorkerConfigPush
	_ = json.Unmarshal(pushEnv.Payload, &push)
	if push.ConfigHash != regAck.ConfigHash {
		t.Fatalf("expected config_push hash %q == register_ack hash %q", push.ConfigHash, regAck.ConfigHash)
	}

	listBefore := httptest.NewRecorder()
	panelMux.ServeHTTP(listBefore, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
	var beforePayload struct {
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	_ = json.Unmarshal(listBefore.Body.Bytes(), &beforePayload)
	if len(beforePayload.Workers) != 1 || beforePayload.Workers[0].ConfigSync == nil || beforePayload.Workers[0].ConfigSync.State != protocol.ConfigSyncStateSyncing || beforePayload.Workers[0].ConfigSync.TargetHash != regAck.ConfigHash {
		t.Fatalf("expected syncing with targetHash=%q before ack, got %+v", regAck.ConfigHash, beforePayload.Workers)
	}

	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ID:          "wk-heal",
		ConfigHash:  push.ConfigHash,
		AppliedHash: push.ConfigHash,
		OK:          true,
	}); err != nil {
		t.Fatalf("write config_ack: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		listAfter := httptest.NewRecorder()
		panelMux.ServeHTTP(listAfter, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
		var afterPayload struct {
			Workers []protocol.WorkerInfo `json:"workers"`
		}
		_ = json.Unmarshal(listAfter.Body.Bytes(), &afterPayload)
		if len(afterPayload.Workers) == 1 &&
			afterPayload.Workers[0].AppliedHash == regAck.ConfigHash &&
			afterPayload.Workers[0].ConfigHash == regAck.ConfigHash &&
			afterPayload.Workers[0].ConfigSync != nil &&
			afterPayload.Workers[0].ConfigSync.State == protocol.ConfigSyncStateSynced {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("did not converge to synced: %+v", afterPayload.Workers)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestIdenticalReRenderHashSkipsConfigPush(t *testing.T) {
	srv, err := NewMasterServer("stable-secret", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	mux := http.NewServeMux()
	srv.RegisterWorkerRoutes(mux)
	workerHTTP := httptest.NewServer(mux)
	defer workerHTTP.Close()

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, _, err := dialTestWorkerWS(ctx, workerHTTP.URL, "stable-secret", "wk-stable")
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer conn.CloseNow()

	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-stable",
		Name:       "StableNode",
		PublicHost: "198.51.100.32",
		Version:    "1.7.4",
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}
	if _, err := protocol.ReadWSMessage(ctx, conn); err != nil {
		t.Fatalf("read register_ack: %v", err)
	}
	initEnv, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || initEnv.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected initial config_push, got %+v err=%v", initEnv, err)
	}
	var initPush protocol.WorkerConfigPush
	_ = json.Unmarshal(initEnv.Payload, &initPush)
	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ID:          "wk-stable",
		ConfigHash:  initPush.ConfigHash,
		AppliedHash: initPush.ConfigHash,
		OK:          true,
	}); err != nil {
		t.Fatalf("write init config_ack: %v", err)
	}

	// Read frames asynchronously so we can assert no push arrives on an identical re-render.
	pushCh := make(chan protocol.WorkerConfigPush, 4)
	go func() {
		for {
			env, rErr := protocol.ReadWSMessage(ctx, conn)
			if rErr != nil {
				return
			}
			if env.Type == protocol.WSMsgConfigPush {
				var p protocol.WorkerConfigPush
				if json.Unmarshal(env.Payload, &p) == nil {
					pushCh <- p
				}
			}
		}
	}()

	// Invalidate desired config without changing any active config (creating a disabled inbound renders identically).
	disabled := false
	ibBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "wk-stable",
		Remark:   "Disabled-VLESS",
		Protocol: "vless",
		Port:     19443,
		Enabled:  &disabled,
	})
	ibRec := httptest.NewRecorder()
	panelMux.ServeHTTP(ibRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(ibBody)))
	if ibRec.Code != http.StatusCreated {
		t.Fatalf("create disabled inbound failed: %d %s", ibRec.Code, ibRec.Body.String())
	}

	select {
	case unexpected := <-pushCh:
		t.Fatalf("expected identical re-render hash %q to skip config_push, got push %+v", initPush.ConfigHash, unexpected)
	case <-time.After(250 * time.Millisecond):
	}

	// Now create an active inbound + bound user -> hash changes -> push must arrive immediately.
	enabled := true
	activeBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "wk-stable",
		Remark:   "Active-VLESS",
		Protocol: "vless",
		Port:     19444,
		Enabled:  &enabled,
	})
	activeRec := httptest.NewRecorder()
	panelMux.ServeHTTP(activeRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(activeBody)))
	if activeRec.Code != http.StatusCreated {
		t.Fatalf("create active inbound failed: %d %s", activeRec.Code, activeRec.Body.String())
	}
	stableUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "stable-alice@example.com",
		Enable: &enabled,
	})
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	testBindUsersToAllInbounds(t, srv, stableUsr.ID)

	select {
	case activePush := <-pushCh:
		if activePush.ConfigHash == "" || activePush.ConfigHash == initPush.ConfigHash {
			t.Fatalf("expected changed configHash after active inbound create, got %q", activePush.ConfigHash)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for active config_push")
	}
}

func TestStaleFailedTargetHashFlipsToSyncingOnConfigChange(t *testing.T) {
	srv, err := NewMasterServer("fail-secret", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	mux := http.NewServeMux()
	srv.RegisterWorkerRoutes(mux)
	workerHTTP := httptest.NewServer(mux)
	defer workerHTTP.Close()

	panelMux := http.NewServeMux()
	srv.registerPanelHandlers(panelMux, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, _, err := dialTestWorkerWS(ctx, workerHTTP.URL, "fail-secret", "wk-stale-fail")
	if err != nil {
		t.Fatalf("dial worker WS: %v", err)
	}
	defer conn.CloseNow()

	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgRegister, protocol.WorkerRegisterRequest{
		ID:         "wk-stale-fail",
		Name:       "StaleFailNode",
		PublicHost: "198.51.100.33",
		Version:    "1.7.4",
	}); err != nil {
		t.Fatalf("write register: %v", err)
	}
	if _, err := protocol.ReadWSMessage(ctx, conn); err != nil {
		t.Fatalf("read register_ack: %v", err)
	}
	push1Env, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || push1Env.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected push1, got %+v err=%v", push1Env, err)
	}
	var push1 protocol.WorkerConfigPush
	_ = json.Unmarshal(push1Env.Payload, &push1)

	if err := protocol.WriteWSMessage(ctx, conn, protocol.WSMsgConfigAck, protocol.WorkerConfigAck{
		ID:         "wk-stale-fail",
		ConfigHash: push1.ConfigHash,
		OK:         false,
		Error:      "validation failed",
		ConfigSync: &protocol.ConfigSyncStatus{
			State:      protocol.ConfigSyncStateFailed,
			TargetHash: push1.ConfigHash,
			Error:      "validation failed",
		},
	}); err != nil {
		t.Fatalf("write failed config_ack: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		rec := httptest.NewRecorder()
		panelMux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
		var p struct {
			Workers []protocol.WorkerInfo `json:"workers"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if len(p.Workers) == 1 && p.Workers[0].ConfigSync != nil && p.Workers[0].ConfigSync.State == protocol.ConfigSyncStateFailed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected initial failed ConfigSync state, got %+v", p.Workers)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Mutate config with active inbound+user -> new desiredHash != push1.ConfigHash -> Master flips failed -> syncing immediately.
	ibBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "wk-stale-fail",
		Remark:   "Recovery-VLESS",
		Protocol: "vless",
		Port:     18443,
	})
	ibRec := httptest.NewRecorder()
	panelMux.ServeHTTP(ibRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(ibBody)))
	if ibRec.Code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %s", ibRec.Code, ibRec.Body.String())
	}
	enFail := true
	failUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "fail-alice@example.com",
		Enable: &enFail,
	})
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	testBindUsersToAllInbounds(t, srv, failUsr.ID)

	push2Env, err := protocol.ReadWSMessage(ctx, conn)
	if err != nil || push2Env.Type != protocol.WSMsgConfigPush {
		t.Fatalf("expected push2, got %+v err=%v", push2Env, err)
	}
	var push2 protocol.WorkerConfigPush
	_ = json.Unmarshal(push2Env.Payload, &push2)
	if push2.ConfigHash == push1.ConfigHash {
		t.Fatalf("expected push2 hash to differ from push1")
	}

	recAfter := httptest.NewRecorder()
	panelMux.ServeHTTP(recAfter, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
	var payloadAfter struct {
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	_ = json.Unmarshal(recAfter.Body.Bytes(), &payloadAfter)
	if len(payloadAfter.Workers) != 1 || payloadAfter.Workers[0].ConfigSync == nil ||
		payloadAfter.Workers[0].ConfigSync.State != protocol.ConfigSyncStateSyncing ||
		payloadAfter.Workers[0].ConfigSync.TargetHash != push2.ConfigHash ||
		payloadAfter.Workers[0].ConfigSync.Error != "" {
		t.Fatalf("expected stale failed state to flip to clean syncing on new desiredHash %q, got %+v", push2.ConfigHash, payloadAfter.Workers)
	}
}
