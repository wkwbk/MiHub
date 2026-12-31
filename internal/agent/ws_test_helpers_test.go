package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/certstore"
)

func generateTestCertPEM(t *testing.T, validFor time.Duration, hosts ...string) ([]byte, []byte) {
	t.Helper()
	if len(hosts) == 0 {
		hosts = []string{"localhost"}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: hosts[0]},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(validFor),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("MarshalECPrivateKey: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
}

func testSetWorkerOnline(t *testing.T, srv *MasterServer, workerID string, online bool) {
	t.Helper()
	if srv == nil || srv.hub == nil {
		return
	}
	if !online {
		if sess := srv.hub.takeSession(workerID); sess != nil {
			sess.closeNow()
		}
		return
	}
	sess := newWorkerSession(srv.hub.context(), workerID, nil, false)
	oldSess, ok := srv.hub.registerSession(workerID, sess)
	if ok {
		if oldSess != nil && oldSess != sess {
			oldSess.closeNow()
		}
		t.Cleanup(func() {
			if srv.hub.unregisterSessionIfMatch(workerID, sess) {
				sess.closeNow()
			}
		})
	}
}

func testRegisterWorker(t *testing.T, srv *MasterServer, req protocol.WorkerRegisterRequest) string {
	t.Helper()
	hash, err := srv.processWorkerRegister(&req, false)
	if err != nil {
		t.Fatalf("processWorkerRegister(%s) failed: %v", req.ID, err)
	}
	testSetWorkerOnline(t, srv, req.ID, true)
	return hash
}

type testHeartbeatSnapshot struct {
	OK            bool
	ConfigHash    string
	NeedsUpdate   bool
	XrayConfig    string
	SingboxConfig string
	PortHopping   []protocol.PortHopRule
	SniMux        []protocol.SniMuxConfig
	Commands      []protocol.WorkerCommand
	WantLogs      bool
	LogsLimit     int
}

func testWorkerHeartbeatSnapshot(t *testing.T, srv *MasterServer, req protocol.WorkerHeartbeatRequest) testHeartbeatSnapshot {
	t.Helper()
	if err := srv.processWorkerTelemetry(&req); err != nil {
		t.Fatalf("processWorkerTelemetry(%s) failed: %v", req.ID, err)
	}

	now := time.Now()
	push, desiredHash, _, renderErr := srv.resolveWorkerDesiredConfig(req.ID, now)
	if renderErr != nil {
		t.Fatalf("resolveWorkerDesiredConfig(%s) failed: %v", req.ID, renderErr)
	}
	needsUpdate := desiredHash != "" && strings.TrimSpace(req.AppliedHash) != desiredHash

	srv.mu.Lock()
	var cmds []protocol.WorkerCommand
	var pendingCertDomains []string
	var certStore *certstore.Store
	if needsUpdate {
		cmds, _ = srv.drainWorkerCommandsLocked(req.ID)
	} else {
		cmds, pendingCertDomains, certStore, _ = srv.takeWorkerCommandsAndPendingCertsLocked(req.ID)
	}
	srv.mu.Unlock()
	wantLogs := srv.workerLogBuf.IsWanted(req.ID, now)
	if !needsUpdate {
		cmds = hydratePendingCertCommands(req.ID, certStore, cmds, pendingCertDomains)
	}

	var renderedConfig, renderedSingboxConfig string
	var portHoppingRules []protocol.PortHopRule
	var sniMuxConfigs []protocol.SniMuxConfig
	if needsUpdate {
		renderedConfig = push.XrayConfig
		renderedSingboxConfig = push.SingboxConfig
		portHoppingRules = push.PortHopping
		sniMuxConfigs = push.SniMux
	}

	logsLimit := 0
	if wantLogs {
		logsLimit = maxWorkerLogLines
	}

	return testHeartbeatSnapshot{
		OK:            true,
		ConfigHash:    desiredHash,
		NeedsUpdate:   needsUpdate,
		XrayConfig:    renderedConfig,
		SingboxConfig: renderedSingboxConfig,
		PortHopping:   portHoppingRules,
		SniMux:        sniMuxConfigs,
		Commands:      cmds,
		WantLogs:      wantLogs,
		LogsLimit:     logsLimit,
	}
}

func dialTestWorkerWS(ctx context.Context, baseURL, token, headerWorkerID string) (*websocket.Conn, *http.Response, error) {
	wsURL, err := protocol.HTTPToWSURL(baseURL, "/api/v1/worker/ws", true)
	if err != nil {
		return nil, nil, err
	}
	hc, err := protocol.BuildWSHTTPClient("", true)
	if err != nil {
		return nil, nil, err
	}
	hdr := http.Header{}
	if strings.TrimSpace(token) != "" {
		hdr.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}
	if strings.TrimSpace(headerWorkerID) != "" {
		hdr.Set("X-MiHub-Worker-ID", strings.TrimSpace(headerWorkerID))
	}
	conn, resp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPClient: hc,
		HTTPHeader: hdr,
	})
	if err == nil && conn != nil {
		conn.SetReadLimit(protocol.WSReadLimit)
	}
	return conn, resp, err
}

func testBindUsersToScope(t *testing.T, srv *MasterServer, scope protocol.InboundScope, userIDs ...string) {
	t.Helper()
	scope.Enabled = true
	norm, err := scope.Normalized()
	if err != nil {
		t.Fatalf("normalize scope: %v", err)
	}
	for _, uid := range userIDs {
		cur, ok := srv.GetUserSnapshot(uid)
		if !ok {
			t.Fatalf("user %q not found for scope binding", uid)
		}
		en := cur.Enable
		if _, found, err := srv.UpdateMemberUser(context.Background(), uid, protocol.UpsertUserRequest{
			Email:        cur.Email,
			Note:         cur.Note,
			Tags:         cur.Tags,
			UUID:         cur.UUID,
			Password:     cur.Password,
			Flow:         cur.Flow,
			Enable:       &en,
			ExpiryTime:   cur.ExpiryTime,
			TotalGB:      cur.TotalGB,
			ResetDay:     cur.ResetDay,
			MaxOnlineIPs: cur.MaxOnlineIPs,
			MaxIPAction:  cur.MaxIPAction,
			Scope:        &norm,
		}); err != nil || !found {
			t.Fatalf("UpdateMemberUser(%s) scope failed: found=%v err=%v", uid, found, err)
		}
	}
}

func testBindUsersToAllInbounds(t *testing.T, srv *MasterServer, userIDs ...string) {
	t.Helper()
	testBindUsersToScope(t, srv, protocol.InboundScope{
		Enabled: true,
		Mode:    protocol.ScopeModeAll,
	}, userIDs...)
}
