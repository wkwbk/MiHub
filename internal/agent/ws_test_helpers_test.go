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
	certstore "github.com/wkwbk/MiHub/internal/agent/certmgr/store"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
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

func testRegisterWorker(t *testing.T, srv *MasterServer, req protocol.WorkerRegisterRequest) int64 {
	t.Helper()
	ver, err := srv.processWorkerRegister(&req, false)
	if err != nil {
		t.Fatalf("processWorkerRegister(%s) failed: %v", req.ID, err)
	}
	testSetWorkerOnline(t, srv, req.ID, true)
	return ver
}

type testHeartbeatSnapshot struct {
	OK            bool
	ConfigVersion int64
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
	nowMs := now.UnixMilli()

	srv.mu.Lock()
	snap := srv.buildWorkerHeartbeatSnapshotNoCertIOLocked(req.ID, req.AppliedVersion, now)
	var cmds []protocol.WorkerCommand
	var pendingCertDomains []string
	var certStore *certstore.Store
	if !snap.needsUpdate {
		cmds, pendingCertDomains, certStore, _ = srv.takeWorkerCommandsAndPendingCertsLocked(req.ID)
	}
	wantLogs := srv.workerLogsWantedUntil != nil && now.Before(srv.workerLogsWantedUntil[req.ID])
	srv.mu.Unlock()
	cmds = hydratePendingCertCommands(req.ID, certStore, cmds, pendingCertDomains)

	var renderedConfig, renderedSingboxConfig string
	var portHoppingRules []protocol.PortHopRule
	var sniMuxConfigs []protocol.SniMuxConfig
	if snap.needsUpdate {
		var err error
		renderedConfig, renderedSingboxConfig, portHoppingRules, sniMuxConfigs, err = renderWorkerHeartbeatConfigs(&snap, nowMs)
		if err != nil {
			t.Fatalf("renderWorkerHeartbeatConfigs(%s) failed: %v", req.ID, err)
		}
		srv.mu.Lock()
		cmds, _ = srv.drainWorkerCommandsLocked(req.ID)
		srv.mu.Unlock()
	}

	logsLimit := 0
	if wantLogs {
		logsLimit = maxWorkerLogLines
	}

	return testHeartbeatSnapshot{
		OK:            true,
		ConfigVersion: snap.desiredVer,
		NeedsUpdate:   snap.needsUpdate,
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

func testBindUsersToSource(t *testing.T, srv *MasterServer, profileID string, src protocol.ProfileSelfHostedSource, userIDs ...string) {
	t.Helper()
	if strings.TrimSpace(profileID) == "" {
		profileID = "test-prof-all"
	}
	src.Enabled = true
	norm, err := src.Normalized()
	if err != nil {
		t.Fatalf("normalize selfHostedSource: %v", err)
	}
	srv.mu.RLock()
	existing := make([]protocol.ProfileAuthBinding, 0, len(srv.profileBindings)+1)
	replaced := false
	for _, b := range srv.profileBindings {
		if b.ProfileID == profileID {
			b.Enabled = true
			b.SelfHostedSource = norm
			b.MemberIDs = append([]string(nil), userIDs...)
			replaced = true
		}
		existing = append(existing, b)
	}
	if !replaced {
		existing = append(existing, protocol.ProfileAuthBinding{
			ProfileID:        profileID,
			ProfileName:      profileID,
			Enabled:          true,
			SelfHostedSource: norm,
			MemberIDs:        append([]string(nil), userIDs...),
		})
	}
	srv.mu.RUnlock()
	if _, err := srv.SyncProfileBindings(context.Background(), existing); err != nil {
		t.Fatalf("SyncProfileBindings: %v", err)
	}
}

func testBindUsersToAllInbounds(t *testing.T, srv *MasterServer, userIDs ...string) {
	t.Helper()
	testBindUsersToSource(t, srv, "test-prof-all", protocol.ProfileSelfHostedSource{
		Enabled: true,
		Mode:    protocol.SelfHostedModeAll,
	}, userIDs...)
}
