package agent

import (
	"bytes"
	"context"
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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/notify"
)

func TestLoadStatePersistsAndRestoresInbounds(t *testing.T) {
	dir := t.TempDir()
	srv1, err := NewMasterServer("tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 1 failed: %v", err)
	}
	t.Cleanup(func() { _ = srv1.Close() })

	testRegisterWorker(t, srv1, protocol.WorkerRegisterRequest{
		ID:         "jp-01",
		Name:       "JP-Tokyo-01",
		PublicHost: "jp.example.com",
	})

	createBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "jp-01",
		Remark:   "JP-Main",
		Protocol: "vless",
		Port:     24443,
		StreamSettings: &protocol.StreamSettings{
			Network:  "tcp",
			Security: "reality",
			RealitySettings: &protocol.RealitySettings{
				Dest:        "www.microsoft.com:443",
				ServerNames: []string{"www.microsoft.com"},
				PublicKey:   "TEST_PUB",
				PrivateKey:  "TEST_PRIV",
				ShortIds:    []string{"abcd1234"},
			},
		},
	})
	createRec := httptest.NewRecorder()
	srv1.handleInbounds(createRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createBody)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create inbound failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)

	// Create decoupled user and authorize via profile binding
	usr, err := srv1.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email: "alice@example.com",
	})
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	testBindUsersToSource(t, srv1, "prof-1", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{createResp.Inbound.ID},
	}, usr.ID)

	// Reload from disk in a fresh MasterServer instance
	srv2, err := NewMasterServer("tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 2 failed: %v", err)
	}
	t.Cleanup(func() { _ = srv2.Close() })
	if len(srv2.state.Inbounds) != 1 || len(srv2.state.Users) != 1 {
		t.Fatalf("expected 1 persisted inbound & 1 user, got inbounds=%d users=%d", len(srv2.state.Inbounds), len(srv2.state.Users))
	}
	testBindUsersToSource(t, srv2, "prof-1", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{createResp.Inbound.ID},
	}, usr.ID)
	inbGetRec := httptest.NewRecorder()
	srv2.handleInbounds(inbGetRec, httptest.NewRequest(http.MethodGet, "/api/v1/inbounds", nil))
	var inbList struct {
		Inbounds []protocol.InboundSpec `json:"inbounds"`
	}
	_ = json.Unmarshal(inbGetRec.Body.Bytes(), &inbList)
	if len(inbList.Inbounds) != 1 || len(inbList.Inbounds[0].Clients) != 1 || !strings.Contains(inbList.Inbounds[0].Clients[0].ShareLink, "pbk=TEST_PUB") {
		t.Fatalf("expected materialized client with shareLink, got %+v", inbList.Inbounds)
	}
}

func TestWorkerCommandsLogsAndMetricsFlow(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer failed: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// Register worker
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "jp-01",
		Name:       "JP-Tokyo",
		PublicHost: "1.2.3.4",
		OS:         "linux",
		Arch:       "amd64",
	})

	// Queue invalid action -> 400
	badCmdRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(badCmdRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/jp-01/command", strings.NewReader(`{"action":"rm_rf"}`)))
	if badCmdRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid action, got %d", badCmdRec.Code)
	}

	// Queue restart_xray command
	cmdRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(cmdRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/jp-01/command", strings.NewReader(`{"action":"restart_xray"}`)))
	if cmdRec.Code != http.StatusOK {
		t.Fatalf("command queue status %d: %s", cmdRec.Code, cmdRec.Body.String())
	}

	// Worker heartbeat #1 reports metrics and receives queued command
	hbResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID: "jp-01",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"xray": {Installed: true, Running: true, Version: "Xray 25.1.1"},
		},
		Metrics: &protocol.HostMetrics{
			CPUPercent:    18.5,
			MemUsedBytes:  256 * 1024 * 1024,
			MemTotalBytes: 1024 * 1024 * 1024,
			UptimeSec:     3600,
			RxBytesPerSec: 12000,
			TxBytesPerSec: 45000,
		},
	})
	if len(hbResp.Commands) != 1 || hbResp.Commands[0].Action != "restart_xray" {
		t.Fatalf("expected 1 restart_xray command in heartbeat response, got %+v", hbResp.Commands)
	}
	if err := srv.processWorkerLogsUpload(&protocol.WorkerLogsUploadRequest{
		ID:    "jp-01",
		Lines: []string{"line 1", "line 2"},
	}); err != nil {
		t.Fatalf("processWorkerLogsUpload: %v", err)
	}
	srv.processWorkerCommandResult("jp-01", protocol.CommandResult{
		ID:         hbResp.Commands[0].ID,
		Action:     "restart_xray",
		OK:         true,
		Message:    "xray restarted",
		FinishedAt: time.Now().UTC(),
	})

	// Heartbeat #2 confirms command queue was drained
	hb2Resp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID: "jp-01",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"xray": {Installed: true, Running: true, Version: "Xray 25.1.1"},
		},
	})
	if len(hb2Resp.Commands) != 0 {
		t.Fatalf("expected drained command queue, still got %+v", hb2Resp.Commands)
	}

	// Check GET /api/v1/workers/{id}/logs
	logsRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(logsRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/jp-01/logs", nil))
	if logsRec.Code != http.StatusOK {
		t.Fatalf("logs status %d: %s", logsRec.Code, logsRec.Body.String())
	}
	var logsPayload struct {
		Success           bool                    `json:"success"`
		Lines             []string                `json:"lines"`
		LastCommandResult *protocol.CommandResult `json:"lastCommandResult"`
	}
	if err := json.Unmarshal(logsRec.Body.Bytes(), &logsPayload); err != nil {
		t.Fatalf("decode logs response: %v", err)
	}
	if len(logsPayload.Lines) != 2 || logsPayload.Lines[1] != "line 2" {
		t.Fatalf("unexpected logs lines: %+v", logsPayload.Lines)
	}
	if logsPayload.LastCommandResult == nil || !logsPayload.LastCommandResult.OK {
		t.Fatalf("expected ok lastCommandResult, got %+v", logsPayload.LastCommandResult)
	}

	// Check GET /api/v1/workers includes Metrics
	wksRec := httptest.NewRecorder()
	srv.handleWorkers(wksRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
	var wksPayload struct {
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	_ = json.Unmarshal(wksRec.Body.Bytes(), &wksPayload)
	if len(wksPayload.Workers) != 1 || wksPayload.Workers[0].Metrics == nil || wksPayload.Workers[0].Metrics.CPUPercent != 18.5 {
		t.Fatalf("expected worker metrics cpu=18.5, got %+v", wksPayload.Workers)
	}
}

func TestWorkerCertIssueCommandAndHeartbeat(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer failed: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "cdn-01",
		Name:       "CDN-Edge-01",
		PublicHost: "203.0.113.5",
		OS:         "linux",
		Arch:       "amd64",
	})

	// Reject invalid domain
	badRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(badRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/cdn-01/certs/issue", strings.NewReader(`{"domain":"../evil"}`)))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid domain, got %d", badRec.Code)
	}

	// Queue valid issue_cert command
	okRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(okRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/cdn-01/certs/issue", strings.NewReader(`{"domain":"CDN.Example.com","email":"ops@example.com"}`)))
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for issue_cert, got %d: %s", okRec.Code, okRec.Body.String())
	}

	// Heartbeat receives issue_cert command and reports local certs[]
	hbResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID: "cdn-01",
		Certs: []protocol.CertInfo{
			{
				Domain:   "cdn.example.com",
				CertFile: "/opt/worker/certs/cdn.example.com/fullchain.pem",
				KeyFile:  "/opt/worker/certs/cdn.example.com/privkey.pem",
				Issuer:   "R10",
				DaysLeft: 89,
			},
		},
	})
	if len(hbResp.Commands) != 1 || hbResp.Commands[0].Action != "issue_cert" || hbResp.Commands[0].Domain != "cdn.example.com" {
		t.Fatalf("expected issue_cert command, got %+v", hbResp.Commands)
	}

	wksRec := httptest.NewRecorder()
	srv.handleWorkers(wksRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
	var wksPayload struct {
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	_ = json.Unmarshal(wksRec.Body.Bytes(), &wksPayload)
	if len(wksPayload.Workers) != 1 || len(wksPayload.Workers[0].Certs) != 1 || wksPayload.Workers[0].Certs[0].DaysLeft != 89 {
		t.Fatalf("expected worker certs reported, got %+v", wksPayload.Workers)
	}
}

func TestCrossWorkerRelayOrchestration(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer failed: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	for _, wk := range []protocol.WorkerRegisterRequest{
		{ID: "hk-entry", Name: "HK-Entry", PublicHost: "203.0.113.10", OS: "linux", Arch: "amd64"},
		{ID: "jp-exit", Name: "JP-Exit", PublicHost: "198.51.100.20", OS: "linux", Arch: "amd64"},
	} {
		testRegisterWorker(t, srv, wk)
	}

	// Self-relay rejected
	selfBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID:            "hk-entry",
		Remark:              "Self-Loop",
		Protocol:            "vless",
		Port:                24443,
		RelayTargetWorkerID: "hk-entry",
	})
	selfRec := httptest.NewRecorder()
	srv.handleInbounds(selfRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(selfBody)))
	if selfRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for self-relay, got %d", selfRec.Code)
	}

	// Create entry inbound on hk-entry relaying to jp-exit
	createBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID:            "hk-entry",
		Remark:              "HK-Relay-Entry",
		Protocol:            "vless",
		Port:                24443,
		RelayTargetWorkerID: "jp-exit",
	})
	createRec := httptest.NewRecorder()
	srv.handleInbounds(createRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createBody)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create relay inbound failed (%d): %s", createRec.Code, createRec.Body.String())
	}
	var createPayload struct {
		Success bool                 `json:"success"`
		Inbound protocol.InboundSpec `json:"inbound"`
		Relay   map[string]any       `json:"relay"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createPayload); err != nil {
		t.Fatalf("decode create payload: %v", err)
	}
	if createPayload.Relay["outboundTag"] != "relay-to-jp-exit" || createPayload.Relay["landingCreated"] != true {
		t.Fatalf("unexpected relay summary: %+v", createPayload.Relay)
	}

	// Verify jp-exit automatically gained internal landing VLESS+REALITY inbound with subSync=false
	inbRec := httptest.NewRecorder()
	srv.handleInbounds(inbRec, httptest.NewRequest(http.MethodGet, "/api/v1/inbounds", nil))
	var inbList struct {
		Inbounds []protocol.InboundSpec `json:"inbounds"`
	}
	_ = json.Unmarshal(inbRec.Body.Bytes(), &inbList)
	var foundLanding *protocol.InboundSpec
	for i := range inbList.Inbounds {
		if inbList.Inbounds[i].WorkerID == "jp-exit" {
			foundLanding = &inbList.Inbounds[i]
			break
		}
	}
	if foundLanding == nil || foundLanding.Protocol != "vless" || foundLanding.StreamSettings.Security != "reality" {
		t.Fatalf("expected auto-created VLESS+REALITY landing inbound on jp-exit, got %+v", foundLanding)
	}
	if len(foundLanding.Clients) != 1 {
		t.Fatalf("expected 1 internal client on landing inbound, got %+v", foundLanding.Clients)
	}

	// Heartbeat hk-entry to pull rendered xray-config.json and confirm relay outbound + routing rule
	hbEntryResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{ID: "hk-entry", AppliedHash: ""})
	if !hbEntryResp.NeedsUpdate || !strings.Contains(hbEntryResp.XrayConfig, `"tag": "relay-to-jp-exit"`) {
		t.Fatalf("expected relay-to-jp-exit outbound in rendered hk-entry xrayConfig, got: %s", hbEntryResp.XrayConfig)
	}
	if !strings.Contains(hbEntryResp.XrayConfig, `"outboundTag": "relay-to-jp-exit"`) {
		t.Fatalf("expected routing rule targeting relay-to-jp-exit in xrayConfig, got: %s", hbEntryResp.XrayConfig)
	}
	if !strings.Contains(hbEntryResp.XrayConfig, `"address": "198.51.100.20"`) {
		t.Fatalf("expected jp-exit publicHost in outbound address, got: %s", hbEntryResp.XrayConfig)
	}

	// Clear relayTargetWorkerId via PUT and confirm relay routing rule is removed
	clearBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID:            "hk-entry",
		Remark:              "HK-Direct-Now",
		Protocol:            "vless",
		Port:                24443,
		RelayTargetWorkerID: "",
	})
	putRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(putRec, httptest.NewRequest(http.MethodPut, "/api/v1/inbounds/"+createPayload.Inbound.ID, bytes.NewReader(clearBody)))
	if putRec.Code != http.StatusOK {
		t.Fatalf("clear relay failed: %d %s", putRec.Code, putRec.Body.String())
	}

	rulesRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(rulesRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/hk-entry/routing", nil))
	if strings.Contains(rulesRec.Body.String(), `"rule-relay-`+createPayload.Inbound.ID+`"`) {
		t.Fatalf("expected auto-managed relay rule to be deleted after clearing relayTargetWorkerId: %s", rulesRec.Body.String())
	}
}

func TestDualCoreConfigAndSingboxLifecycle(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "dual-1",
		Name:       "Dual-Host",
		PublicHost: "dual.example.com",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"xray":     {Installed: true},
			"sing-box": {Installed: true},
		},
	})

	// Create one Hysteria2 inbound and one VLESS inbound
	hy2Body, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "dual-1",
		Remark:   "HY2-Test",
		Protocol: "hysteria2",
		Port:     8443,
		Hysteria2Settings: &protocol.Hysteria2Settings{
			UpMbps:       100,
			DownMbps:     200,
			ObfsType:     "salamander",
			ObfsPassword: "salamander-pass",
		},
	})
	hy2Rec := httptest.NewRecorder()
	srv.handleInbounds(hy2Rec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(hy2Body)))
	if hy2Rec.Code != http.StatusCreated {
		t.Fatalf("create hy2 failed: %d %s", hy2Rec.Code, hy2Rec.Body.String())
	}
	var hy2Resp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(hy2Rec.Body.Bytes(), &hy2Resp)

	vlessBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "dual-1",
		Remark:   "VLESS-Test",
		Protocol: "vless",
		Port:     24443,
	})
	vlessRec := httptest.NewRecorder()
	srv.handleInbounds(vlessRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(vlessBody)))
	if vlessRec.Code != http.StatusCreated {
		t.Fatalf("create vless failed: %d %s", vlessRec.Code, vlessRec.Body.String())
	}
	var vlessResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(vlessRec.Body.Bytes(), &vlessResp)

	dualUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email: "dual-user",
	})
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	testBindUsersToSource(t, srv, "prof-dual", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{hy2Resp.Inbound.ID, vlessResp.Inbound.ID},
	}, dualUsr.ID)
	getDualRec := httptest.NewRecorder()
	srv.handleUsers(getDualRec, httptest.NewRequest(http.MethodGet, "/api/v1/users", nil))
	if !strings.Contains(getDualRec.Body.String(), "hysteria2://") {
		t.Fatalf("expected hysteria2:// link in user response: %s", getDualRec.Body.String())
	}

	hbResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID:          "dual-1",
		AppliedHash: "",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"xray":     {Installed: true, Running: true},
			"sing-box": {Installed: true, Running: true},
		},
	})
	if !hbResp.NeedsUpdate {
		t.Fatalf("expected NeedsUpdate=true")
	}
	if !strings.Contains(hbResp.XrayConfig, `"protocol": "vless"`) || strings.Contains(hbResp.XrayConfig, "hysteria2") {
		t.Fatalf("expected xrayConfig to include vless and skip hysteria2, got:\n%s", hbResp.XrayConfig)
	}
	if !strings.Contains(hbResp.SingboxConfig, `"type": "hysteria2"`) || strings.Contains(hbResp.SingboxConfig, "vless") {
		t.Fatalf("expected singboxConfig to include hysteria2 and skip vless, got:\n%s", hbResp.SingboxConfig)
	}
}

func TestToggleConfigPreviewAndStateBackupRestore(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "bk-1",
		Name:       "Backup-Host",
		PublicHost: "bk.example.com",
	})

	createBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "bk-1",
		Remark:   "VLESS-BK",
		Protocol: "vless",
		Port:     24443,
	})
	createRec := httptest.NewRecorder()
	srv.handleInbounds(createRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createBody)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d", createRec.Code)
	}
	var createPayload struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createPayload)
	if !createPayload.Inbound.Enabled {
		t.Fatal("expected created inbound to be enabled")
	}

	bkUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email: "bk-user",
	})
	if err != nil {
		t.Fatalf("create bk-user failed: %v", err)
	}
	testBindUsersToSource(t, srv, "prof-bk", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{createPayload.Inbound.ID},
	}, bkUsr.ID)
	_, hashBeforeToggle, _, err := srv.resolveWorkerDesiredConfig("bk-1", time.Now())
	if err != nil || hashBeforeToggle == "" {
		t.Fatalf("expected valid hashBeforeToggle, got %q err=%v", hashBeforeToggle, err)
	}

	// Toggle inbound OFF with empty body (flips enabled)
	toggleRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(toggleRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/"+createPayload.Inbound.ID+"/toggle", nil))
	if toggleRec.Code != http.StatusOK {
		t.Fatalf("toggle off failed: %d %s", toggleRec.Code, toggleRec.Body.String())
	}
	var toggleResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(toggleRec.Body.Bytes(), &toggleResp)
	_, hashAfterToggle, _, err := srv.resolveWorkerDesiredConfig("bk-1", time.Now())
	if err != nil || hashAfterToggle == "" {
		t.Fatalf("expected valid hashAfterToggle, got %q err=%v", hashAfterToggle, err)
	}
	if toggleResp.Inbound.Enabled || hashAfterToggle == hashBeforeToggle {
		t.Fatalf("expected enabled=false and changed configHash, got enabled=%v hash=%q", toggleResp.Inbound.Enabled, hashAfterToggle)
	}

	// Explicit toggle ON
	onBody, _ := json.Marshal(map[string]bool{"enabled": true})
	toggleOnRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(toggleOnRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/"+createPayload.Inbound.ID+"/toggle", bytes.NewReader(onBody)))
	if toggleOnRec.Code != http.StatusOK {
		t.Fatalf("toggle on failed: %d", toggleOnRec.Code)
	}
	_ = json.Unmarshal(toggleOnRec.Body.Bytes(), &toggleResp)
	if !toggleResp.Inbound.Enabled {
		t.Fatal("expected explicit enabled=true")
	}

	// Config preview endpoint
	prevRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(prevRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/bk-1/config-preview", nil))
	if prevRec.Code != http.StatusOK {
		t.Fatalf("config preview failed: %d %s", prevRec.Code, prevRec.Body.String())
	}
	var prevResp struct {
		Success       bool   `json:"success"`
		ConfigHash    string `json:"configHash"`
		XrayConfig    string `json:"xrayConfig"`
		SingboxConfig string `json:"singboxConfig"`
	}
	_ = json.Unmarshal(prevRec.Body.Bytes(), &prevResp)
	if !prevResp.Success || prevResp.ConfigHash == "" || !strings.Contains(prevResp.XrayConfig, `"protocol": "vless"`) {
		t.Fatalf("expected rendered xrayConfig and configHash in preview, got: %+v", prevResp)
	}

	// Export state and import into fresh MasterServer
	expRec := httptest.NewRecorder()
	srv.handleStateExport(expRec, httptest.NewRequest(http.MethodGet, "/api/v1/state/export", nil))
	if expRec.Code != http.StatusOK {
		t.Fatalf("export failed: %d %s", expRec.Code, expRec.Body.String())
	}

	srv2, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer 2: %v", err)
	}
	t.Cleanup(func() { _ = srv2.Close() })
	impRec := httptest.NewRecorder()
	srv2.handleStateImport(impRec, httptest.NewRequest(http.MethodPost, "/api/v1/state/import", bytes.NewReader(expRec.Body.Bytes())))
	if impRec.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", impRec.Code, impRec.Body.String())
	}
	if len(srv2.state.Workers) != 1 || len(srv2.state.Inbounds) != 1 {
		t.Fatalf("expected restored 1 worker & 1 inbound, got workers=%d inbounds=%d", len(srv2.state.Workers), len(srv2.state.Inbounds))
	}
	if srv2.desiredGen["bk-1"] == 0 {
		t.Fatalf("expected imported worker desiredGen invalidated, got 0")
	}
	testBindUsersToSource(t, srv2, "prof-bk", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{createPayload.Inbound.ID},
	}, bkUsr.ID)
	_, importedHash, _, impErr := srv2.resolveWorkerDesiredConfig("bk-1", time.Now())
	if impErr != nil || importedHash != prevResp.ConfigHash {
		t.Fatalf("expected imported worker desired configHash %q, got %q (err=%v)", prevResp.ConfigHash, importedHash, impErr)
	}
}

func TestDeleteWorkerCleansUpStateAndInbounds(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "old-1",
		Name:       "Old-Host",
		PublicHost: "old.example.com",
	})

	createBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "old-1",
		Remark:   "Old-VLESS",
		Protocol: "vless",
		Port:     24443,
	})
	createRec := httptest.NewRecorder()
	srv.handleInbounds(createRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createBody)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create inbound failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(createRec.Body.Bytes(), &createResp)

	obRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(obRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/old-1/outbounds", strings.NewReader(`{"protocol":"freedom","tag":"custom-direct"}`)))
	if obRec.Code != http.StatusCreated {
		t.Fatalf("add outbound failed: %d %s", obRec.Code, obRec.Body.String())
	}

	rtRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(rtRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/old-1/routing", strings.NewReader(`{"preset":"block-bt-ads"}`)))
	if rtRec.Code != http.StatusCreated {
		t.Fatalf("add routing rule failed: %d %s", rtRec.Code, rtRec.Body.String())
	}

	cmdRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(cmdRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/old-1/command", strings.NewReader(`{"action":"restart_xray"}`)))
	if cmdRec.Code != http.StatusOK {
		t.Fatalf("queue command failed: %d %s", cmdRec.Code, cmdRec.Body.String())
	}

	if err := srv.processWorkerLogsUpload(&protocol.WorkerLogsUploadRequest{
		ID:    "old-1",
		Lines: []string{"old log"},
	}); err != nil {
		t.Fatalf("processWorkerLogsUpload: %v", err)
	}

	delRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/workers/old-1", nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete worker failed: %d %s", delRec.Code, delRec.Body.String())
	}
	var delResp struct {
		Success              bool     `json:"success"`
		DeletedInboundIDs    []string `json:"deletedInboundIds"`
		DeletedInboundsCount int      `json:"deletedInboundsCount"`
	}
	if err := json.Unmarshal(delRec.Body.Bytes(), &delResp); err != nil {
		t.Fatalf("decode delete response: %v", err)
	}
	if !delResp.Success || delResp.DeletedInboundsCount != 1 || len(delResp.DeletedInboundIDs) != 1 || delResp.DeletedInboundIDs[0] != createResp.Inbound.ID {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}

	if _, exists := srv.state.Workers["old-1"]; exists {
		t.Fatalf("expected worker old-1 deleted from state")
	}
	if _, exists := srv.state.Inbounds[createResp.Inbound.ID]; exists {
		t.Fatalf("expected inbound deleted from state")
	}
	if _, exists := srv.state.Outbounds["old-1"]; exists {
		t.Fatalf("expected outbounds deleted from state")
	}
	if _, exists := srv.state.Rules["old-1"]; exists {
		t.Fatalf("expected rules deleted from state")
	}
	if _, exists := srv.desiredGen["old-1"]; exists {
		t.Fatalf("expected desiredGen deleted from state")
	}
	if srv.workerLogBuf.HasLogs("old-1") {
		t.Fatalf("expected workerLogs deleted")
	}
	if _, exists := srv.pendingCommands["old-1"]; exists {
		t.Fatalf("expected pendingCommands deleted")
	}

	// Reload from disk to verify persistence
	srvReloaded, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer reload: %v", err)
	}
	t.Cleanup(func() { _ = srvReloaded.Close() })
	if len(srvReloaded.state.Workers) != 0 || len(srvReloaded.state.Inbounds) != 0 {
		t.Fatalf("expected persisted cleanup after reload, got workers=%d inbounds=%d", len(srvReloaded.state.Workers), len(srvReloaded.state.Inbounds))
	}

	// Second delete returns 404
	delAgainRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(delAgainRec, httptest.NewRequest(http.MethodDelete, "/api/v1/workers/old-1", nil))
	if delAgainRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on deleting missing worker, got %d", delAgainRec.Code)
	}
}

func TestCloudflareConfigIsolationAndCertPush(t *testing.T) {
	const cfToken = "cf-super-secret-token-123"
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+cfToken {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"message": "bad token"}}})
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]string{"id": "t1", "status": "active"}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []map[string]string{{"id": "z1", "name": "example.com", "status": "active"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cfSrv.Close()

	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.cfBaseURL = cfSrv.URL

	// Save & verify CF provider via /api/v1/dns-providers
	cfgRec := httptest.NewRecorder()
	srv.handleDNSProviders(cfgRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Cloudflare","type":"cloudflare","apiToken":"`+cfToken+`","isDefault":true}`)))
	if cfgRec.Code != http.StatusCreated || strings.Contains(cfgRec.Body.String(), cfToken) {
		t.Fatalf("unexpected CF provider save response (%d): %s", cfgRec.Code, cfgRec.Body.String())
	}

	// GET dns-providers never returns plaintext token
	getCfgRec := httptest.NewRecorder()
	srv.handleDNSProviders(getCfgRec, httptest.NewRequest(http.MethodGet, "/api/v1/dns-providers", nil))
	if !strings.Contains(getCfgRec.Body.String(), `"hasToken":true`) || strings.Contains(getCfgRec.Body.String(), cfToken) {
		t.Fatalf("dns-providers GET leaked or missed token flag: %s", getCfgRec.Body.String())
	}

	// Export state never leaks plaintext CF token
	expRec := httptest.NewRecorder()
	srv.handleStateExport(expRec, httptest.NewRequest(http.MethodGet, "/api/v1/state/export", nil))
	if strings.Contains(expRec.Body.String(), cfToken) {
		t.Fatalf("state export leaked CF token!")
	}

	// Zones endpoint works via Master proxy
	zonesRec := httptest.NewRecorder()
	srv.handleCloudflareZones(zonesRec, httptest.NewRequest(http.MethodGet, "/api/v1/dns/zones", nil))
	if zonesRec.Code != http.StatusOK || !strings.Contains(zonesRec.Body.String(), `"example.com"`) {
		t.Fatalf("zones endpoint failed (%d): %s", zonesRec.Code, zonesRec.Body.String())
	}

	// Register an online worker
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "edge-1",
		Name:       "Edge-1",
		PublicHost: "198.51.100.2",
	})

	// Install wildcard cert on Master and push to all online workers
	certPEM, keyPEM := generateTestCertPEM(t, 80*24*time.Hour, "*.example.com")
	if _, err := srv.certStore.InstallCertPEM("*.example.com", certPEM, keyPEM); err != nil {
		t.Fatalf("InstallCertPEM: %v", err)
	}

	pushRec := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(pushRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/%2A.example.com/push", strings.NewReader(`{"all":true}`)))
	if pushRec.Code != http.StatusOK {
		t.Fatalf("push failed (%d): %s", pushRec.Code, pushRec.Body.String())
	}

	// Worker heartbeat receives sync_cert command without CF token
	hbResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{ID: "edge-1"})
	rawResp, _ := json.Marshal(hbResp)
	if strings.Contains(string(rawResp), cfToken) {
		t.Fatalf("heartbeat response leaked CF token!")
	}
	if len(hbResp.Commands) != 1 || hbResp.Commands[0].Action != "sync_cert" || hbResp.Commands[0].Domain != "*.example.com" || hbResp.Commands[0].CertPEM == "" || hbResp.Commands[0].KeyPEM == "" {
		t.Fatalf("expected sync_cert command in heartbeat, got %+v", hbResp.Commands)
	}
}

func TestShareHostPortAndRelaySafetyGuards(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	for _, w := range []protocol.WorkerRegisterRequest{
		{ID: "wk-a", Name: "Worker-A", PublicHost: "198.51.100.1"},
		{ID: "wk-b", Name: "Worker-B", PublicHost: "198.51.100.2"},
		{ID: "wk-c", Name: "Worker-C", PublicHost: "198.51.100.3"},
	} {
		testRegisterWorker(t, srv, w)
	}

	// Reject invalid sharePort
	badPortRec := httptest.NewRecorder()
	srv.handleInbounds(badPortRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"wk-a","remark":"BadPort","protocol":"vless","port":10000,"sharePort":70000
	}`)))
	if badPortRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid sharePort, got %d", badPortRec.Code)
	}

	// Create A -> B relay inbound with ShareHost & SharePort overrides
	abRec := httptest.NewRecorder()
	srv.handleInbounds(abRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"wk-a","remark":"A-Entry","protocol":"vless","listen":"127.0.0.1","port":10080,
		"shareHost":"cdn.a.example.com","sharePort":443,"relayTargetWorkerId":"wk-b"
	}`)))
	if abRec.Code != http.StatusCreated {
		t.Fatalf("create A->B relay failed (%d): %s", abRec.Code, abRec.Body.String())
	}
	var abResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
		Relay   struct {
			LandingInboundID string `json:"landingInboundId"`
		} `json:"relay"`
	}
	_ = json.Unmarshal(abRec.Body.Bytes(), &abResp)
	if abResp.Inbound.RelayLandingInboundID == "" || abResp.Inbound.RelayLandingInboundID != abResp.Relay.LandingInboundID {
		t.Fatalf("expected RelayLandingInboundID stored, got %+v", abResp.Inbound)
	}
	abUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email: "relay-user",
	})
	if err != nil {
		t.Fatalf("create relay-user failed: %v", err)
	}
	testBindUsersToSource(t, srv, "prof-relay", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{abResp.Inbound.ID},
	}, abUsr.ID)
	getABRec := httptest.NewRecorder()
	srv.handleUsers(getABRec, httptest.NewRequest(http.MethodGet, "/api/v1/users", nil))
	if !strings.Contains(getABRec.Body.String(), "@cdn.a.example.com:443?") {
		t.Fatalf("expected shareHost/sharePort override in user shareLink, got (%d) %s", getABRec.Code, getABRec.Body.String())
	}

	// Deleting landing inbound on wk-b must be blocked with 409 Conflict
	delLandingRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(delLandingRec, httptest.NewRequest(http.MethodDelete, "/api/v1/inbounds/"+abResp.Relay.LandingInboundID, nil))
	if delLandingRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict deleting referenced landing inbound, got %d (%s)", delLandingRec.Code, delLandingRec.Body.String())
	}

	// Direct 2-hop cycle B -> A must be rejected (400)
	baRec := httptest.NewRecorder()
	srv.handleInbounds(baRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"wk-b","remark":"B-Cycle","protocol":"vless","port":20001,"relayTargetWorkerId":"wk-a"
	}`)))
	if baRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for 2-hop relay cycle B->A, got %d (%s)", baRec.Code, baRec.Body.String())
	}

	// Create B -> C (allowed), then reject 3-hop cycle C -> A (400)
	bcRec := httptest.NewRecorder()
	srv.handleInbounds(bcRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"wk-b","remark":"B-Entry","protocol":"vless","port":20002,"relayTargetWorkerId":"wk-c"
	}`)))
	if bcRec.Code != http.StatusCreated {
		t.Fatalf("expected B->C relay to succeed (%d): %s", bcRec.Code, bcRec.Body.String())
	}
	caRec := httptest.NewRecorder()
	srv.handleInbounds(caRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"wk-c","remark":"C-Cycle","protocol":"vless","port":20003,"relayTargetWorkerId":"wk-a"
	}`)))
	if caRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for 3-hop relay cycle C->A, got %d (%s)", caRec.Code, caRec.Body.String())
	}

	// Clear relayTargetWorkerId on A-Entry, then deleting landing inbound on wk-b succeeds
	clearRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(clearRec, httptest.NewRequest(http.MethodPut, "/api/v1/inbounds/"+abResp.Inbound.ID, strings.NewReader(`{
		"workerId":"wk-a","remark":"A-Entry","protocol":"vless","listen":"127.0.0.1","port":10080,
		"shareHost":"cdn.a.example.com","sharePort":443,"relayTargetWorkerId":""
	}`)))
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear relay failed (%d): %s", clearRec.Code, clearRec.Body.String())
	}
	delAfterRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(delAfterRec, httptest.NewRequest(http.MethodDelete, "/api/v1/inbounds/"+abResp.Relay.LandingInboundID, nil))
	if delAfterRec.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting unreferenced landing inbound, got %d (%s)", delAfterRec.Code, delAfterRec.Body.String())
	}
}

func TestSingboxRemoteCommandsAndLogsMetadata(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "sb-01",
		Name:       "SB-Node",
		PublicHost: "203.0.113.10",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"sing-box": {Installed: true, Version: "v1.11.4"},
		},
	})

	for _, action := range []string{"restart_singbox", "upgrade_singbox"} {
		rec := httptest.NewRecorder()
		srv.handleWorkerSubroutes(rec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/sb-01/command", strings.NewReader(`{"action":"`+action+`"}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("command %s expected 200, got %d: %s", action, rec.Code, rec.Body.String())
		}
	}

	hbResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID: "sb-01",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"sing-box": {Installed: true, Running: true, Version: "v1.11.4"},
		},
	})
	if len(hbResp.Commands) != 2 || hbResp.Commands[0].Action != "restart_singbox" || hbResp.Commands[1].Action != "upgrade_singbox" {
		t.Fatalf("expected sing-box commands queued, got %+v", hbResp.Commands)
	}

	logsRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(logsRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/sb-01/logs", nil))
	if logsRec.Code != http.StatusOK || !strings.Contains(logsRec.Body.String(), `"sing-box":{"installed":true,"running":true,"version":"v1.11.4"}`) {
		t.Fatalf("expected sing-box metadata in logs endpoint, got (%d): %s", logsRec.Code, logsRec.Body.String())
	}
}

func TestPortConflictMonthlyResetBatchOpsOnlineUsersAndIPStrategy(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "ops-1",
		Name:       "Ops-Host",
		PublicHost: "198.51.100.50",
	})

	// 1. Port conflict checks: TCP 443 + UDP 443 OK; TCP 443 + TCP 443 -> 409; SS 443 + UDP 443 -> 409
	tcpRec := httptest.NewRecorder()
	srv.handleInbounds(tcpRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"ops-1","remark":"VLESS-443","protocol":"vless","port":443
	}`)))
	if tcpRec.Code != http.StatusCreated {
		t.Fatalf("create TCP 443 failed: %d %s", tcpRec.Code, tcpRec.Body.String())
	}
	var tcpCreated struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(tcpRec.Body.Bytes(), &tcpCreated)

	hy2Rec := httptest.NewRecorder()
	srv.handleInbounds(hy2Rec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"ops-1","remark":"HY2-443","protocol":"hysteria2","port":443
	}`)))
	if hy2Rec.Code != http.StatusCreated {
		t.Fatalf("UDP 443 should coexist with TCP 443, got %d: %s", hy2Rec.Code, hy2Rec.Body.String())
	}
	var hy2Created struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(hy2Rec.Body.Bytes(), &hy2Created)

	dupTCPRec := httptest.NewRecorder()
	srv.handleInbounds(dupTCPRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"ops-1","remark":"Trojan-443","protocol":"trojan","port":443
	}`)))
	if dupTCPRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate TCP 443, got %d (%s)", dupTCPRec.Code, dupTCPRec.Body.String())
	}

	ssConflictRec := httptest.NewRecorder()
	srv.handleInbounds(ssConflictRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"ops-1","remark":"SS-443","protocol":"shadowsocks","port":443
	}`)))
	if ssConflictRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for SS on port 443, got %d (%s)", ssConflictRec.Code, ssConflictRec.Body.String())
	}

	// Create disabled TCP 443, then toggle ON must fail with 409
	disabledRec := httptest.NewRecorder()
	srv.handleInbounds(disabledRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"ops-1","remark":"Disabled-443","protocol":"vmess","port":443,"enabled":false
	}`)))
	if disabledRec.Code != http.StatusCreated {
		t.Fatalf("creating disabled inbound on used port should succeed, got %d: %s", disabledRec.Code, disabledRec.Body.String())
	}
	var disCreated struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(disabledRec.Body.Bytes(), &disCreated)

	toggleConflictRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(toggleConflictRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/"+disCreated.Inbound.ID+"/toggle", strings.NewReader(`{"enabled":true}`)))
	if toggleConflictRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 toggling ON conflicting inbound, got %d", toggleConflictRec.Code)
	}

	// 2. Online user tracking & hydration
	opsUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email: "ops-user",
	})
	if err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	testBindUsersToSource(t, srv, "prof-ops", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{tcpCreated.Inbound.ID, hy2Created.Inbound.ID},
	}, opsUsr.ID)
	testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID:          "ops-1",
		OnlineUsers: map[string]int{opsUsr.EffectiveTelemetryKey(): 2},
	})

	wksRec := httptest.NewRecorder()
	srv.handleWorkers(wksRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers", nil))
	var wksResp struct {
		Workers []protocol.WorkerInfo `json:"workers"`
	}
	_ = json.Unmarshal(wksRec.Body.Bytes(), &wksResp)
	if wksResp.Workers[0].OnlineUsersCount != 1 {
		t.Fatalf("expected OnlineUsersCount=1, got %d", wksResp.Workers[0].OnlineUsersCount)
	}

	inbListRec := httptest.NewRecorder()
	srv.handleInbounds(inbListRec, httptest.NewRequest(http.MethodGet, "/api/v1/inbounds", nil))
	var inbListResp struct {
		Inbounds []protocol.InboundSpec `json:"inbounds"`
	}
	_ = json.Unmarshal(inbListRec.Body.Bytes(), &inbListResp)
	foundOnline := false
	for _, ib := range inbListResp.Inbounds {
		if ib.ID == tcpCreated.Inbound.ID && ib.OnlineCount == 1 && ib.Clients[0].Online {
			foundOnline = true
		}
	}
	if !foundOnline {
		t.Fatalf("expected inbound OnlineCount=1 and client Online=true in GET /api/v1/inbounds")
	}

	// 3. Outbound DomainStrategy PUT + Config Preview
	obPutRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(obPutRec, httptest.NewRequest(http.MethodPut, "/api/v1/workers/ops-1/outbounds/ob-direct", strings.NewReader(`{"domainStrategy":"prefer_ipv4"}`)))
	if obPutRec.Code != http.StatusOK {
		t.Fatalf("outbound PUT domainStrategy failed: %d %s", obPutRec.Code, obPutRec.Body.String())
	}
	prevRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(prevRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/ops-1/config-preview", nil))
	var prevPayload struct {
		XrayConfig    string `json:"xrayConfig"`
		SingboxConfig string `json:"singboxConfig"`
	}
	if err := json.Unmarshal(prevRec.Body.Bytes(), &prevPayload); err != nil {
		t.Fatalf("decode config preview: %v", err)
	}
	if !strings.Contains(prevPayload.XrayConfig, `"domainStrategy": "UseIPv4v6"`) ||
		!strings.Contains(prevPayload.SingboxConfig, `"strategy": "prefer_ipv4"`) {
		t.Fatalf("expected IP strategy in Xray and sing-box preview, xray=%s\nsingbox=%s", prevPayload.XrayConfig, prevPayload.SingboxConfig)
	}

	// 4. Batch disable + delete with single config invalidation
	genBefore := srv.desiredGen["ops-1"]
	batchDisBody, _ := json.Marshal(map[string]any{
		"action": "disable",
		"ids":    []string{tcpCreated.Inbound.ID, hy2Created.Inbound.ID},
	})
	batchRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(batchRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/batch", bytes.NewReader(batchDisBody)))
	if batchRec.Code != http.StatusOK {
		t.Fatalf("batch disable failed: %d %s", batchRec.Code, batchRec.Body.String())
	}
	if srv.desiredGen["ops-1"] != genBefore+1 {
		t.Fatalf("expected single config invalidation from %d to %d, got %d", genBefore, genBefore+1, srv.desiredGen["ops-1"])
	}

	// 5. Monthly auto-reset & QuotaDisabled re-enable vs manually disabled preservation
	lastMonth := time.Date(2026, 10, 5, 1, 0, 0, 0, time.UTC).UnixMilli()
	resetTime := time.Date(2026, 11, 10, 0, 5, 0, 0, time.UTC)
	srv.mu.Lock()
	srv.state.Users["q-user"] = &protocol.UserSpec{
		ID: "q-user", Email: "quota-user", Enable: false, QuotaDisabled: true,
		Up: 500, Down: 700, ResetDay: 10, LastResetAt: lastMonth,
	}
	srv.state.Users["m-user"] = &protocol.UserSpec{
		ID: "m-user", Email: "manual-off", Enable: false, QuotaDisabled: false,
		Up: 300, Down: 400, ResetDay: 10, LastResetAt: lastMonth,
	}
	srv.runLifecycleTickLocked(resetTime)
	qUser := *srv.state.Users["q-user"]
	mUser := *srv.state.Users["m-user"]
	srv.mu.Unlock()

	if qUser.Up != 0 || qUser.Down != 0 || !qUser.Enable || qUser.QuotaDisabled {
		t.Fatalf("expected quota-disabled user reset & re-enabled, got %+v", qUser)
	}
	if mUser.Up != 0 || mUser.Down != 0 || mUser.Enable {
		t.Fatalf("expected manually disabled user traffic reset while staying disabled, got %+v", mUser)
	}

	// Second tick in same month should not reset again
	srv.mu.Lock()
	srv.state.Users["q-user"].Up = 123
	srv.runLifecycleTickLocked(resetTime.Add(2 * time.Hour))
	upAfterSecondTick := srv.state.Users["q-user"].Up
	srv.mu.Unlock()
	if upAfterSecondTick != 123 {
		t.Fatalf("expected no double-reset in same month, got Up=%d", upAfterSecondTick)
	}

	// 6. upgrade_worker and update_geodata commands accepted
	for _, action := range []string{"upgrade_worker", "update_geodata"} {
		rec := httptest.NewRecorder()
		srv.handleWorkerSubroutes(rec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/ops-1/command", strings.NewReader(`{"action":"`+action+`"}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for command %s, got %d: %s", action, rec.Code, rec.Body.String())
		}
	}
}

func TestSniMuxAnyTLSPortHoppingGHProxyNotifyAndNetDiag(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "adv-1",
		Name:       "Adv-Node",
		PublicHost: "203.0.113.88",
		Cores: map[string]protocol.CoreRuntimeStatus{
			"sing-box": {Installed: true},
		},
	})

	// 1. Two SniMux inbounds on TCP 443 with disjoint SNIs (VLESS REALITY + AnyTLS) -> OK
	vlessMuxRec := httptest.NewRecorder()
	srv.handleInbounds(vlessMuxRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"adv-1","remark":"VLESS-Mux","protocol":"vless","port":443,"sniMux":true,
		"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"serverNames":["a.example.com"]}}
	}`)))
	if vlessMuxRec.Code != http.StatusCreated {
		t.Fatalf("create VLESS SniMux failed: %d %s", vlessMuxRec.Code, vlessMuxRec.Body.String())
	}

	anyMuxRec := httptest.NewRecorder()
	srv.handleInbounds(anyMuxRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"adv-1","remark":"AnyTLS-Mux","protocol":"anytls","port":443,"sniMux":true,
		"streamSettings":{"network":"tcp","security":"tls","tlsSettings":{"serverName":"b.example.com"}}
	}`)))
	if anyMuxRec.Code != http.StatusCreated {
		t.Fatalf("create AnyTLS SniMux failed: %d %s", anyMuxRec.Code, anyMuxRec.Body.String())
	}
	var anyMuxResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(anyMuxRec.Body.Bytes(), &anyMuxResp)

	// Duplicate SNI on same port must return 409 Conflict
	dupSNIRec := httptest.NewRecorder()
	srv.handleInbounds(dupSNIRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"adv-1","remark":"Dup-SNI","protocol":"trojan","port":443,"sniMux":true,
		"streamSettings":{"network":"tcp","security":"tls","tlsSettings":{"serverName":"a.example.com"}}
	}`)))
	if dupSNIRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate SNI on SniMux port, got %d (%s)", dupSNIRec.Code, dupSNIRec.Body.String())
	}

	// Hysteria2 with portHopping on UDP 443 alongside TCP 443 SniMux
	hy2HopRec := httptest.NewRecorder()
	srv.handleInbounds(hy2HopRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", strings.NewReader(`{
		"workerId":"adv-1","remark":"HY2-MuxPort","protocol":"hysteria2","port":443,
		"hysteria2Settings":{"portHopping":"20000-30000"}
	}`)))
	if hy2HopRec.Code != http.StatusCreated {
		t.Fatalf("create HY2 portHopping failed: %d %s", hy2HopRec.Code, hy2HopRec.Body.String())
	}
	var hy2HopResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(hy2HopRec.Body.Bytes(), &hy2HopResp)

	advUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email: "adv-user",
	})
	if err != nil {
		t.Fatalf("create adv user failed: %v", err)
	}
	testBindUsersToAllInbounds(t, srv, advUsr.ID)
	getAdvRec := httptest.NewRecorder()
	srv.handleUsers(getAdvRec, httptest.NewRequest(http.MethodGet, "/api/v1/users", nil))
	if !strings.Contains(getAdvRec.Body.String(), "anytls://") || !strings.Contains(getAdvRec.Body.String(), "mport=20000-30000") {
		t.Fatalf("expected anytls:// and mport=20000-30000 in user links: %s", getAdvRec.Body.String())
	}

	// 2. Heartbeat receives SniMux + PortHopping + loopback rewrites and saves NetDiag & TrafficHistory
	hbResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID:          "adv-1",
		AppliedHash: "",
		Traffic: &protocol.TrafficReport{
			Inbounds: map[string]protocol.TrafficCounter{
				"vless-443": {Up: 1024, Down: 2048},
			},
		},
	})
	now := time.Now().UTC()
	tOld := now.Add(-25 * time.Hour).Format(time.RFC3339)
	tFull := now.Add(-2 * time.Hour).Format(time.RFC3339)
	tLat := now.Format(time.RFC3339)

	srv.mu.Lock()
	// Old point > 24h ago will be pruned once newer points arrive.
	srv.recordWorkerNetDiagLocked(srv.state.Workers["adv-1"], &protocol.NetDiagReport{
		TestedAt: tOld,
		Mode:     "full",
		Results: []protocol.NetDiagItem{
			{Name: "广东电信", Carrier: "CT", Target: "gd-ct-v4.ip.zstaticcdn.com:80", AvgMs: 99, Route: "电信 163"},
		},
	})
	srv.recordWorkerNetDiagLocked(srv.state.Workers["adv-1"], &protocol.NetDiagReport{
		TestedAt: tFull,
		Mode:     "full",
		Results: []protocol.NetDiagItem{
			{Name: "广东电信", Carrier: "CT", Target: "gd-ct-v4.ip.zstaticcdn.com:80", AvgMs: 38, Route: "电信 CN2 GIA", Hops: []string{"59.43.130.1"}},
		},
	})
	// Lightweight latency report preserves Route/Hops/RouteTestedAt from full run and records loss.
	srv.recordWorkerNetDiagLocked(srv.state.Workers["adv-1"], &protocol.NetDiagReport{
		TestedAt: tLat,
		Mode:     "latency",
		Results: []protocol.NetDiagItem{
			{Name: "广东电信", Carrier: "CT", Target: "gd-ct-v4.ip.zstaticcdn.com:80", AvgMs: 41, LossPct: 0},
		},
	})
	// Duplicate same-second report overwrites tail point in place without duplicating history length.
	srv.recordWorkerNetDiagLocked(srv.state.Workers["adv-1"], &protocol.NetDiagReport{
		TestedAt: tLat,
		Mode:     "latency",
		Results: []protocol.NetDiagItem{
			{Name: "广东电信", Carrier: "CT", Target: "gd-ct-v4.ip.zstaticcdn.com:80", AvgMs: 39, LossPct: 0},
		},
	})
	srv.mu.Unlock()
	if len(hbResp.SniMux) != 1 || len(hbResp.SniMux[0].Routes) != 2 || !hbResp.SniMux[0].ProxyProtocol {
		t.Fatalf("expected 1 SniMux config with 2 SNI routes and ProxyProtocol=true, got %+v", hbResp.SniMux)
	}
	portsAssigned := (strings.Contains(hbResp.XrayConfig, `"port": 20000`) && strings.Contains(hbResp.SingboxConfig, `"listen_port": 20001`)) ||
		(strings.Contains(hbResp.XrayConfig, `"port": 20001`) && strings.Contains(hbResp.SingboxConfig, `"listen_port": 20000`))
	if !portsAssigned ||
		!strings.Contains(hbResp.XrayConfig, `"listen": "127.0.0.1"`) ||
		!strings.Contains(hbResp.XrayConfig, `"acceptProxyProtocol": true`) ||
		!strings.Contains(hbResp.SingboxConfig, `"type": "anytls"`) ||
		!strings.Contains(hbResp.SingboxConfig, `"proxy_protocol": true`) {
		t.Fatalf("expected non-ephemeral loopback mux targets (20000/20001) with proxy protocol in xray/singbox config, xray=%s\nsingbox=%s", hbResp.XrayConfig, hbResp.SingboxConfig)
	}
	if len(hbResp.PortHopping) != 1 || hbResp.PortHopping[0].Port != 443 || hbResp.PortHopping[0].Ranges != "20000-30000" {
		t.Fatalf("expected PortHopping rule in heartbeat, got %+v", hbResp.PortHopping)
	}

	// Check GET /api/v1/workers/adv-1/netdiag?hours=1 -> only tLat retained within 1h, Route preserved, and trafficHistory omitted
	ndRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(ndRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/adv-1/netdiag?hours=1", nil))
	if ndRec.Code != http.StatusOK || !strings.Contains(ndRec.Body.String(), "CN2 GIA") || strings.Contains(ndRec.Body.String(), `"trafficHistory"`) {
		t.Fatalf("unexpected netdiag response (%d): %s", ndRec.Code, ndRec.Body.String())
	}
	// Check GET /api/v1/workers/adv-1/metrics-history?window=2m -> returns trafficHistory
	mhRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(mhRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/adv-1/metrics-history?window=2m", nil))
	if mhRec.Code != http.StatusOK || !strings.Contains(mhRec.Body.String(), `"down":2048`) {
		t.Fatalf("unexpected metrics-history traffic response (%d): %s", mhRec.Code, mhRec.Body.String())
	}
	var ndBody struct {
		Latest  *protocol.NetDiagReport        `json:"latest"`
		History []protocol.NetDiagHistoryPoint `json:"history"`
	}
	if err := json.Unmarshal(ndRec.Body.Bytes(), &ndBody); err != nil {
		t.Fatalf("decode netdiag body: %v", err)
	}
	if ndBody.Latest == nil || ndBody.Latest.RouteTestedAt != tFull || len(ndBody.Latest.Results[0].Hops) != 1 {
		t.Fatalf("expected merged routeTestedAt & hops, got %+v", ndBody.Latest)
	}
	if len(ndBody.History) != 1 || ndBody.History[0].TestedAt != tLat || ndBody.History[0].Latencies["CT"] != 39 {
		t.Fatalf("expected 1 deduplicated point (39ms) in 1h window, got %+v", ndBody.History)
	}

	// Check GET/PUT /api/v1/netdiag/config persistence & method validation
	cfgPost := httptest.NewRecorder()
	srv.handleNetDiagConfig(cfgPost, httptest.NewRequest(http.MethodPost, "/api/v1/netdiag/config", strings.NewReader(`{}`)))
	if cfgPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /api/v1/netdiag/config, got %d", cfgPost.Code)
	}
	cfgRec := httptest.NewRecorder()
	srv.handleNetDiagConfig(cfgRec, httptest.NewRequest(http.MethodPut, "/api/v1/netdiag/config", strings.NewReader(`{"targets":[{"carrier":"ct","name":"自定义电信","addr":"1.1.1.1:80"}]}`)))
	if cfgRec.Code != http.StatusOK || !strings.Contains(cfgRec.Body.String(), `"isCustom":true`) {
		t.Fatalf("unexpected PUT /api/v1/netdiag/config response (%d): %s", cfgRec.Code, cfgRec.Body.String())
	}
	cfgGet := httptest.NewRecorder()
	srv.handleNetDiagConfig(cfgGet, httptest.NewRequest(http.MethodGet, "/api/v1/netdiag/config", nil))
	if cfgGet.Code != http.StatusOK || !strings.Contains(cfgGet.Body.String(), "自定义电信") {
		t.Fatalf("unexpected GET /api/v1/netdiag/config response (%d): %s", cfgGet.Code, cfgGet.Body.String())
	}

	// 3. GitHub proxy allowlist check
	if !IsAllowedGitHubProxyURL("https://github.com/XTLS/Xray-core/releases/latest/download/Xray-linux-64.zip", "wkwbk/MiHub") {
		t.Fatal("expected Xray-core download URL allowed")
	}
	if !IsAllowedGitHubProxyURL("https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat", "wkwbk/MiHub") {
		t.Fatal("expected v2ray-rules-dat URL allowed")
	}
	if IsAllowedGitHubProxyURL("https://github.com/evil/repo/releases/download/v1/malware.sh", "wkwbk/MiHub") {
		t.Fatal("expected arbitrary third-party repo rejected")
	}
	if IsAllowedGitHubProxyURL("http://169.254.169.254/latest/meta-data", "wkwbk/MiHub") {
		t.Fatal("expected SSRF metadata URL rejected")
	}
	forbidRec := httptest.NewRecorder()
	srv.handleWorkerGitHubProxy(forbidRec, httptest.NewRequest(http.MethodGet, "/api/v1/worker/gh-proxy/https://example.com/evil", nil))
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed gh-proxy target, got %d", forbidRec.Code)
	}

	// 4. Notify config sync, test delivery, & export redaction
	srv.SetOutboundPolicy(netutil.OutboundPolicy{AllowPrivate: true})
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	cfg := notify.DefaultConfig()
	cfg.Enabled = true
	cfg.TelegramBotToken = "tg-secret-token"
	cfg.TelegramChatID = "1001"
	cfg.WebhookURL = whSrv.URL
	cfg.WebhookSecret = "wh-secret"
	if err := srv.SyncNotifyConfig(cfg); err != nil {
		t.Fatalf("SyncNotifyConfig failed: %v", err)
	}
	gotCfg := srv.NotifyConfig()
	if !gotCfg.Enabled || gotCfg.TelegramBotToken != "tg-secret-token" || gotCfg.WebhookSecret != "wh-secret" {
		t.Fatalf("unexpected NotifyConfig: %+v", gotCfg)
	}

	// Test webhook-only delivery after clearing TelegramBotToken
	cfg.TelegramBotToken = ""
	if err := srv.SyncNotifyConfig(cfg); err != nil {
		t.Fatalf("SyncNotifyConfig clear token failed: %v", err)
	}
	clearedCfg := srv.NotifyConfig()
	if err := srv.notifier.Send(context.Background(), &clearedCfg, "", "test", "MiHub Agent 测试通知", "webhook test"); err != nil {
		t.Fatalf("expected webhook-only Send to succeed, got: %v", err)
	}

	expRec := httptest.NewRecorder()
	srv.handleStateExport(expRec, httptest.NewRequest(http.MethodGet, "/api/v1/state/export", nil))
	if strings.Contains(expRec.Body.String(), "wh-secret") || strings.Contains(expRec.Body.String(), "tg-secret-token") {
		t.Fatal("state export leaked notify secret!")
	}
}

func TestStandardStateImportAndGlobalUserSharedQuota(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	standardPayload := `{
		"state": {
			"workers": {
				"wk-1": {"id":"wk-1","name":"HK-1","publicHost":"198.51.100.1"},
				"wk-2": {"id":"wk-2","name":"JP-2","publicHost":"198.51.100.2"}
			},
			"inbounds": {
				"ib-1": {
					"id":"ib-1","workerId":"wk-1","tag":"vless-443","remark":"HK-VLESS","protocol":"vless","port":443,"enabled":true,
					"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"dest":"www.microsoft.com:443","serverNames":["www.microsoft.com"],"privateKey":"p","publicKey":"k","shortIds":["a"]}}
				},
				"ib-2": {
					"id":"ib-2","workerId":"wk-2","tag":"hy2-8443","remark":"JP-HY2","protocol":"hysteria2","port":8443,"enabled":true,
					"streamSettings":{"network":"udp","security":"tls"}
				}
			},
			"users": {
				"usr-alice": {
					"id":"usr-alice","email":"Alice","uuid":"11111111-1111-4111-8111-111111111111","password":"pw-alice",
					"enable":true,"totalGB":1000,"up":150,"down":350
				}
			}
		}
	}`
	impRec := httptest.NewRecorder()
	srv.handleStateImport(impRec, httptest.NewRequest(http.MethodPost, "/api/v1/state/import", strings.NewReader(standardPayload)))
	if impRec.Code != http.StatusOK {
		t.Fatalf("standard state import failed: %d %s", impRec.Code, impRec.Body.String())
	}
	testBindUsersToAllInbounds(t, srv, "usr-alice")

	if len(srv.state.Users) != 1 {
		t.Fatalf("expected 1 global user, got %d", len(srv.state.Users))
	}
	user := srv.state.Users["usr-alice"]
	if user == nil || user.Up != 150 || user.Down != 350 {
		t.Fatalf("unexpected imported user: %+v", user)
	}

	// Report 600 bytes on wk-1 (150+350+600 = 1100 >= 1000) -> global quota exceeded, invalidates BOTH wk-1 and wk-2
	gen2Before := srv.desiredGen["wk-2"]
	testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID: "wk-1",
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{user.EffectiveTelemetryKey(): {Up: 200, Down: 400}},
		},
	})
	if user.Enable || !user.QuotaDisabled {
		t.Fatalf("expected user auto-disabled by shared quota, got %+v", user)
	}
	if srv.desiredGen["wk-2"] <= gen2Before {
		t.Fatalf("expected wk-2 desiredGen invalidated when shared user exceeded quota on wk-1")
	}
}

func TestGlobalOutboundsRoutingProfilesTemplatesAndAutoGrant(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	for _, wk := range []protocol.WorkerRegisterRequest{
		{ID: "wk-hk", Name: "HK-01", PublicHost: "198.51.100.11", Cores: map[string]protocol.CoreRuntimeStatus{"sing-box": {Installed: true}}},
		{ID: "wk-jp", Name: "JP-01", PublicHost: "198.51.100.12", Cores: map[string]protocol.CoreRuntimeStatus{"sing-box": {Installed: true}}},
	} {
		testRegisterWorker(t, srv, wk)
	}

	// 1. Create users bound via ProfileAuthBinding: all-inbounds profile + hysteria2-only profile
	allUsr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:   "vip-all",
		TotalGB: 5000,
	})
	if err != nil {
		t.Fatalf("create all-scope user failed: %v", err)
	}

	hy2Usr, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email: "hy2-only",
	})
	if err != nil {
		t.Fatalf("create protocol-scope user failed: %v", err)
	}

	testBindUsersToAllInbounds(t, srv, allUsr.ID)
	testBindUsersToSource(t, srv, "prof-hy2", protocol.ProfileSelfHostedSource{
		Enabled:   true,
		Mode:      protocol.SelfHostedModeSelector,
		Protocols: []string{"hysteria2"},
	}, hy2Usr.ID)

	// 2. Deploy inbound templates onto both hosts
	tmplRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(tmplRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/deploy-template", strings.NewReader(`{
		"workerIds":["wk-hk","wk-jp"],"presets":["reality-vision","hysteria2"]
	}`)))
	if tmplRec.Code != http.StatusCreated {
		t.Fatalf("deploy template failed: %d %s", tmplRec.Code, tmplRec.Body.String())
	}
	var tmplResp struct {
		CreatedInbounds []protocol.InboundSpec `json:"createdInbounds"`
	}
	_ = json.Unmarshal(tmplRec.Body.Bytes(), &tmplResp)
	if len(tmplResp.CreatedInbounds) != 4 {
		t.Fatalf("expected 4 deployed inbounds, got %d", len(tmplResp.CreatedInbounds))
	}
	for _, ib := range tmplResp.CreatedInbounds {
		if ib.Protocol == "hysteria2" && len(ib.Clients) != 2 {
			t.Fatalf("expected 2 auto-granted users on HY2 inbound %s, got %d", ib.ID, len(ib.Clients))
		}
		if ib.Protocol == "vless" && len(ib.Clients) != 1 {
			t.Fatalf("expected 1 auto-granted user on VLESS inbound %s, got %d", ib.ID, len(ib.Clients))
		}
	}

	// 3. Create Global Outbound scoped only to wk-jp
	gobRec := httptest.NewRecorder()
	srv.handleGlobalOutbounds(gobRec, httptest.NewRequest(http.MethodPost, "/api/v1/outbounds", strings.NewReader(`{
		"tag":"jp-socks-exit","protocol":"socks","remark":"JP Exit","applyAllWorkers":false,"workerIds":["wk-jp"],
		"settings":{"servers":[{"address":"127.0.0.1","port":1080}]}
	}`)))
	if gobRec.Code != http.StatusCreated {
		t.Fatalf("create global outbound failed: %d %s", gobRec.Code, gobRec.Body.String())
	}

	// 4. Create Routing Profile applied to ALL workers, referencing jp-socks-exit + blocked
	rpRec := httptest.NewRecorder()
	srv.handleRoutingProfiles(rpRec, httptest.NewRequest(http.MethodPost, "/api/v1/routing-profiles", strings.NewReader(`{
		"name":"Global Policy","priority":10,"applyAllWorkers":true,
		"rules":[
			{"remark":"Block BT","enabled":true,"protocol":["bittorrent"],"outboundTag":"blocked"},
			{"remark":"OpenAI JP","enabled":true,"domain":["geosite:openai"],"outboundTag":"jp-socks-exit"}
		]
	}`)))
	if rpRec.Code != http.StatusCreated {
		t.Fatalf("create routing profile failed: %d %s", rpRec.Code, rpRec.Body.String())
	}

	// Verify wk-jp config includes jp-socks-exit & OpenAI rule; wk-hk safely skips OpenAI rule referencing unmounted outbound
	jpPrev := httptest.NewRecorder()
	srv.handleWorkerSubroutes(jpPrev, httptest.NewRequest(http.MethodGet, "/api/v1/workers/wk-jp/config-preview", nil))
	if !strings.Contains(jpPrev.Body.String(), "jp-socks-exit") || !strings.Contains(jpPrev.Body.String(), "geosite:openai") {
		t.Fatalf("expected jp-socks-exit & openai rule on wk-jp: %s", jpPrev.Body.String())
	}

	hkPrev := httptest.NewRecorder()
	srv.handleWorkerSubroutes(hkPrev, httptest.NewRequest(http.MethodGet, "/api/v1/workers/wk-hk/config-preview", nil))
	if strings.Contains(hkPrev.Body.String(), "jp-socks-exit") || !strings.Contains(hkPrev.Body.String(), "bittorrent") {
		t.Fatalf("expected wk-hk to keep bittorrent rule and skip unmounted jp-socks-exit rule: %s", hkPrev.Body.String())
	}
}

func TestDeployInboundTemplateCertValidation(t *testing.T) {
	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	for _, wk := range []protocol.WorkerRegisterRequest{
		{ID: "wk-nocert", Name: "NoCert", PublicHost: "198.51.100.21"},
		{ID: "wk-wild", Name: "WildCard", PublicHost: "198.51.100.22"},
		{ID: "wk-exact", Name: "ExactCert", PublicHost: "198.51.100.23"},
	} {
		testRegisterWorker(t, srv, wk)
	}

	testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID: "wk-wild",
		Certs: []protocol.CertInfo{
			{Domain: "*.example.com", CertFile: "./certs/wild/fullchain.pem", KeyFile: "./certs/wild/privkey.pem", DaysLeft: 60},
		},
	})

	testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{
		ID: "wk-exact",
		Certs: []protocol.CertInfo{
			{Domain: "node.example.com", CertFile: "./certs/node/fullchain.pem", KeyFile: "./certs/node/privkey.pem", DaysLeft: 75},
		},
	})

	// 1. Worker without certs cannot deploy ws-tls-cf
	noCertRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(noCertRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/deploy-template", strings.NewReader(`{
		"workerIds":["wk-nocert"],"presets":["ws-tls-cf"]
	}`)))
	if noCertRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deploying ws-tls-cf without cert, got %d: %s", noCertRec.Code, noCertRec.Body.String())
	}

	// 2. Wildcard cert without explicit tlsServerName is rejected
	wildNoSNIRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(wildNoSNIRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/deploy-template", strings.NewReader(`{
		"workerIds":["wk-wild"],"presets":["ws-tls-cf"]
	}`)))
	if wildNoSNIRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 deploying ws-tls-cf on wildcard cert without SNI, got %d: %s", wildNoSNIRec.Code, wildNoSNIRec.Body.String())
	}

	// 3. Wildcard cert + matching subdomain binds cert paths, SNI, and WS Host
	wildMatchRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(wildMatchRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/deploy-template", strings.NewReader(`{
		"workerIds":["wk-wild"],"presets":["ws-tls-cf"],"tlsServerName":"cdn.example.com"
	}`)))
	if wildMatchRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 deploying ws-tls-cf with matching wildcard SNI, got %d: %s", wildMatchRec.Code, wildMatchRec.Body.String())
	}
	var wildResp struct {
		CreatedInbounds []protocol.InboundSpec `json:"createdInbounds"`
	}
	_ = json.Unmarshal(wildMatchRec.Body.Bytes(), &wildResp)
	if len(wildResp.CreatedInbounds) != 1 ||
		wildResp.CreatedInbounds[0].StreamSettings.TLSSettings == nil ||
		wildResp.CreatedInbounds[0].StreamSettings.TLSSettings.CertFile != "./certs/wild/fullchain.pem" ||
		wildResp.CreatedInbounds[0].StreamSettings.TLSSettings.ServerName != "cdn.example.com" ||
		wildResp.CreatedInbounds[0].StreamSettings.TLSSettings.AllowInsecure ||
		wildResp.CreatedInbounds[0].StreamSettings.WSSettings == nil ||
		wildResp.CreatedInbounds[0].StreamSettings.WSSettings.Host != "cdn.example.com" {
		t.Fatalf("unexpected ws-tls-cf TLS/WS settings: %+v", wildResp.CreatedInbounds)
	}

	// 4. Exact cert with empty tlsServerName auto-fills SNI and binds cert
	exactAutoRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(exactAutoRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/deploy-template", strings.NewReader(`{
		"workerIds":["wk-exact"],"presets":["httpupgrade-tls-cf"]
	}`)))
	if exactAutoRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 deploying httpupgrade-tls-cf on exact cert host, got %d: %s", exactAutoRec.Code, exactAutoRec.Body.String())
	}
	var exactResp struct {
		CreatedInbounds []protocol.InboundSpec `json:"createdInbounds"`
	}
	_ = json.Unmarshal(exactAutoRec.Body.Bytes(), &exactResp)
	if len(exactResp.CreatedInbounds) != 1 ||
		exactResp.CreatedInbounds[0].StreamSettings.TLSSettings == nil ||
		exactResp.CreatedInbounds[0].StreamSettings.TLSSettings.ServerName != "node.example.com" ||
		exactResp.CreatedInbounds[0].StreamSettings.TLSSettings.CertFile != "./certs/node/fullchain.pem" {
		t.Fatalf("unexpected httpupgrade-tls-cf auto-bound cert: %+v", exactResp.CreatedInbounds)
	}

	// 5. Mixed presets on worker without cert: reality-vision succeeds, ws-tls-cf is skipped cleanly
	mixedRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(mixedRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds/deploy-template", strings.NewReader(`{
		"workerIds":["wk-nocert"],"presets":["reality-vision","ws-tls-cf"]
	}`)))
	if mixedRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 partial deploy on mixed presets, got %d: %s", mixedRec.Code, mixedRec.Body.String())
	}
	var mixedResp struct {
		CreatedInbounds []protocol.InboundSpec `json:"createdInbounds"`
		Skipped         []string               `json:"skipped"`
	}
	_ = json.Unmarshal(mixedRec.Body.Bytes(), &mixedResp)
	if len(mixedResp.CreatedInbounds) != 1 || mixedResp.CreatedInbounds[0].Protocol != "vless" || len(mixedResp.Skipped) != 1 {
		t.Fatalf("expected 1 created and 1 skipped, got created=%+v skipped=%+v", mixedResp.CreatedInbounds, mixedResp.Skipped)
	}
}

func TestWorkerActiveSignatureParityWithMaterialization(t *testing.T) {
	srv, err := NewMasterServer("sig-parity-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	now := time.Now()
	nowMs := now.UnixMilli()

	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{ID: "wk-1", Name: "W1"}
	srv.state.Inbounds["ib-vless"] = &protocol.InboundSpec{
		ID:       "ib-vless",
		WorkerID: "wk-1",
		Protocol: "vless",
		Port:     443,
		Enabled:  true,
	}
	srv.state.Inbounds["ib-clientless"] = &protocol.InboundSpec{
		ID:       "ib-clientless",
		WorkerID: "wk-1",
		Protocol: "mixed",
		Port:     1080,
		Enabled:  true,
	}
	srv.state.Inbounds["ib-disabled"] = &protocol.InboundSpec{
		ID:       "ib-disabled",
		WorkerID: "wk-1",
		Protocol: "vless",
		Port:     8443,
		Enabled:  false,
	}
	srv.state.Inbounds["relay-in-1"] = &protocol.InboundSpec{
		ID:       "relay-in-1",
		Tag:      "relay-in-1",
		WorkerID: "wk-1",
		Protocol: "vless",
		Port:     9443,
		Enabled:  true,
		Clients: []protocol.ClientSpec{
			{ID: "rc-active", Enable: true},
			{ID: "rc-disabled", Enable: false},
			{ID: "rc-expired", Enable: true, ExpiryTime: nowMs - 1000},
		},
	}
	srv.state.Users["u-active"] = &protocol.UserSpec{
		ID:     "u-active",
		Email:  "a@test",
		Enable: true,
	}
	srv.state.Users["u-scoped"] = &protocol.UserSpec{
		ID:     "u-scoped",
		Email:  "b@test",
		Enable: true,
	}
	srv.state.Users["u-disabled"] = &protocol.UserSpec{
		ID:     "u-disabled",
		Email:  "c@test",
		Enable: false,
	}
	srv.state.Users["u-expired"] = &protocol.UserSpec{
		ID:         "u-expired",
		Email:      "d@test",
		Enable:     true,
		ExpiryTime: nowMs - 5000,
	}
	srv.mu.Unlock()
	testBindUsersToAllInbounds(t, srv, "u-active", "u-disabled", "u-expired")
	testBindUsersToSource(t, srv, "prof-scoped", protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{"ib-vless"},
	}, "u-scoped")
	srv.mu.Lock()

	got := srv.workerActiveSignatureLocked("wk-1", nowMs)

	// Reference calculation via full materializeInboundLocked
	var expectedParts []string
	for _, ib := range srv.state.Inbounds {
		if ib.WorkerID != "wk-1" || !ib.Enabled {
			continue
		}
		if xraycfg.IsClientlessProtocol(ib.Protocol) {
			expectedParts = append(expectedParts, ib.ID+":standalone")
			continue
		}
		mat := srv.materializeInboundLocked(ib, now)
		for _, c := range xraycfg.ActiveClients(mat, nowMs) {
			expectedParts = append(expectedParts, ib.ID+":"+c.ID)
		}
	}
	slices.Sort(expectedParts)
	want := strings.Join(expectedParts, ",")
	srv.mu.Unlock()

	if got != want {
		t.Fatalf("workerActiveSignatureLocked mismatch:\n got: %q\nwant: %q", got, want)
	}
	if !strings.Contains(got, "ib-clientless:standalone") ||
		!strings.Contains(got, "ib-vless:u-active") ||
		!strings.Contains(got, "ib-vless:u-scoped") ||
		!strings.Contains(got, "relay-in-1:rc-active") ||
		strings.Contains(got, "u-disabled") ||
		strings.Contains(got, "u-expired") ||
		strings.Contains(got, "rc-disabled") ||
		strings.Contains(got, "rc-expired") {
		t.Fatalf("unexpected signature contents: %q", got)
	}
}

func TestMasterCertUploadRenewDeleteAndAutoRenewBehavior(t *testing.T) {
	badCFSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "cf unreachable", http.StatusBadGateway)
	}))
	defer badCFSrv.Close()

	srv, err := NewMasterServer("worker-tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.cfBaseURL = badCFSrv.URL

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "edge-1",
		Name:       "Edge-1",
		PublicHost: "198.51.100.2",
	})

	certPEM, keyPEM := generateTestCertPEM(t, 10*24*time.Hour, "*.example.com", "example.com")

	// 1. Custom PEM upload auto-detects primary domain & pushes to online workers
	uploadPayload, _ := json.Marshal(map[string]any{
		"certPem": string(certPEM),
		"keyPem":  string(keyPEM),
		"pushAll": true,
	})
	upRec := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(upRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/upload", bytes.NewReader(uploadPayload)))
	if upRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on custom cert upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		Success     bool                     `json:"success"`
		Cert        protocol.ManagedCertInfo `json:"cert"`
		QueuedCount int                      `json:"queuedCount"`
	}
	if err := json.Unmarshal(upRec.Body.Bytes(), &upResp); err != nil {
		t.Fatalf("decode upload response: %v", err)
	}
	if upResp.Cert.Domain != "*.example.com" || upResp.Cert.Method != "custom" || upResp.Cert.AutoRenew || upResp.QueuedCount != 1 {
		t.Fatalf("unexpected upload response: %+v", upResp)
	}
	hbResp := testWorkerHeartbeatSnapshot(t, srv, protocol.WorkerHeartbeatRequest{ID: "edge-1"})
	if len(hbResp.Commands) != 1 || hbResp.Commands[0].Action != "sync_cert" || hbResp.Commands[0].Domain != "*.example.com" {
		t.Fatalf("expected sync_cert queued for edge-1, got %+v", hbResp.Commands)
	}

	// 2. Manual renew on custom cert must return 400
	renewCustomRec := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(renewCustomRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/%2A.example.com/renew", nil))
	if renewCustomRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 renewing custom cert, got %d: %s", renewCustomRec.Code, renewCustomRec.Body.String())
	}

	// 3. Auto-renew must skip custom cert even when DaysLeft <= 30
	srv.mu.Lock()
	srv.state.DNSProviders["cf-default"] = &dnsProviderRecord{
		ID:        "cf-default",
		Name:      "Cloudflare",
		Type:      dnsProviderTypeCloudflare,
		Config:    dnsProviderConfig{APIToken: "bad-token"},
		IsDefault: true,
	}
	srv.mu.Unlock()
	srv.renewDueMasterCerts(context.Background())
	certsAfterSkip := srv.listManagedCerts()
	if len(certsAfterSkip) != 1 || certsAfterSkip[0].LastError != "" {
		t.Fatalf("expected custom cert skipped cleanly without error, got %+v", certsAfterSkip)
	}

	// 4. Failed manual renew on DNS-verified cert records LastError
	if _, err := srv.certStore.InstallCertPEM("sub.example.com", certPEM, keyPEM); err != nil {
		t.Fatalf("InstallCertPEM sub: %v", err)
	}
	srv.mu.Lock()
	srv.state.ManagedCerts["sub.example.com"] = &managedCertRecord{
		Domain:    "sub.example.com",
		Domains:   []string{"sub.example.com"},
		Method:    "dns-01",
		AutoRenew: true,
	}
	srv.mu.Unlock()
	renewFailRec := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(renewFailRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/sub.example.com/renew", nil))
	if renewFailRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on failed renew, got %d: %s", renewFailRec.Code, renewFailRec.Body.String())
	}
	var foundErr string
	for _, c := range srv.listManagedCerts() {
		if c.Domain == "sub.example.com" {
			foundErr = c.LastError
		}
	}
	if foundErr == "" {
		t.Fatalf("expected LastError recorded after failed renew")
	}

	// 5. DELETE removes managed cert from disk & state
	delRec := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/certs/%2A.example.com", nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on DELETE cert, got %d: %s", delRec.Code, delRec.Body.String())
	}
	delAgainRec := httptest.NewRecorder()
	srv.handleMasterCertSubroutes(delAgainRec, httptest.NewRequest(http.MethodDelete, "/api/v1/certs/%2A.example.com", nil))
	if delAgainRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting already-removed cert, got %d", delAgainRec.Code)
	}
}

func TestDNSProvidersMultiProviderCRUDAndCertBinding(t *testing.T) {
	const tokenA = "cf-secret-account-alpha-9999"
	const tokenB = "cf-secret-account-beta-8888"

	var cfMu sync.Mutex
	var txtTokensSeen []string
	var zonesTokensSeen []string
	resetTxtTokens := func() {
		cfMu.Lock()
		txtTokensSeen = nil
		cfMu.Unlock()
	}
	snapshotTxtTokens := func() []string {
		cfMu.Lock()
		defer cfMu.Unlock()
		return append([]string(nil), txtTokensSeen...)
	}
	snapshotZoneTokens := func() []string {
		cfMu.Lock()
		defer cfMu.Unlock()
		return append([]string(nil), zonesTokensSeen...)
	}
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		tok := strings.TrimPrefix(auth, "Bearer ")
		if tok != tokenA && tok != tokenB {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"message": "unauthorized"}}})
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]string{"id": "tok-ok", "status": "active"}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			if qName := r.URL.Query().Get("name"); qName != "" {
				if tok == tokenB && strings.HasSuffix(qName, "team.example.org") {
					_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []map[string]string{{"id": "zone-b", "name": "team.example.org", "status": "active"}}})
					return
				}
				if tok == tokenA && strings.HasSuffix(qName, "example.org") {
					_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []map[string]string{{"id": "zone-a", "name": "team.example.org", "status": "active"}}})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
				return
			}
			cfMu.Lock()
			zonesTokensSeen = append(zonesTokensSeen, tok)
			cfMu.Unlock()
			if tok == tokenB {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []map[string]string{{"id": "zone-b", "name": "team.example.org", "status": "active"}}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []map[string]string{
					{"id": "zone-a", "name": "alpha.example.com", "status": "active"},
					{"id": "zone-a-org", "name": "example.org", "status": "active"},
				}})
			}
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/dns_records"):
			cfMu.Lock()
			txtTokensSeen = append(txtTokensSeen, tok)
			cfMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "txt-1", "type": "TXT", "name": "_acme-challenge.app.team.example.org"}})
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/dns_records/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]string{"id": "txt-1"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cfSrv.Close()

	// Minimal mock ACME server that issues 20-day certs (so auto-renew also triggers immediately)
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Mock Test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)
	var acmeMu sync.Mutex
	authzStatus := "pending"
	var issuedCertPEM []byte
	var acmeSrv *httptest.Server
	acmeSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Replay-Nonce", "nonce-next")
		switch r.URL.Path {
		case "/directory":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"newNonce":   acmeSrv.URL + "/new-nonce",
				"newAccount": acmeSrv.URL + "/new-acct",
				"newOrder":   acmeSrv.URL + "/new-order",
			})
		case "/new-nonce":
			w.WriteHeader(http.StatusNoContent)
		case "/new-acct":
			w.Header().Set("Location", acmeSrv.URL+"/acct/1")
			w.WriteHeader(http.StatusCreated)
		case "/new-order":
			acmeMu.Lock()
			authzStatus = "pending"
			acmeMu.Unlock()
			w.Header().Set("Location", acmeSrv.URL+"/order/1")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":         "pending",
				"authorizations": []string{acmeSrv.URL + "/authz/1"},
				"finalize":       acmeSrv.URL + "/order/1/finalize",
			})
		case "/authz/1":
			acmeMu.Lock()
			st := authzStatus
			acmeMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":     st,
				"identifier": map[string]string{"type": "dns", "value": "app.team.example.org"},
				"challenges": []map[string]string{{"type": "dns-01", "url": acmeSrv.URL + "/chal/1", "token": "tok-1"}},
			})
		case "/chal/1":
			acmeMu.Lock()
			authzStatus = "valid"
			acmeMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid"})
		case "/order/1/finalize":
			var reqJWS struct {
				Payload string `json:"payload"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqJWS)
			rawPay, _ := base64.RawURLEncoding.DecodeString(reqJWS.Payload)
			var finReq struct {
				CSR string `json:"csr"`
			}
			_ = json.Unmarshal(rawPay, &finReq)
			csrDER, _ := base64.RawURLEncoding.DecodeString(finReq.CSR)
			csr, _ := x509.ParseCertificateRequest(csrDER)
			leafTmpl := &x509.Certificate{
				SerialNumber: big.NewInt(55),
				Subject:      csr.Subject,
				DNSNames:     csr.DNSNames,
				NotBefore:    time.Now().Add(-time.Hour),
				NotAfter:     time.Now().Add(20 * 24 * time.Hour),
				KeyUsage:     x509.KeyUsageDigitalSignature,
			}
			leafDER, _ := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, csr.PublicKey, caKey)
			pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
			acmeMu.Lock()
			issuedCertPEM = pemBytes
			acmeMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid", "certificate": acmeSrv.URL + "/cert/1"})
		case "/order/1":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "valid", "certificate": acmeSrv.URL + "/cert/1"})
		case "/cert/1":
			acmeMu.Lock()
			pemOut := append([]byte(nil), issuedCertPEM...)
			acmeMu.Unlock()
			_, _ = w.Write(pemOut)
		default:
			http.NotFound(w, r)
		}
	}))
	defer acmeSrv.Close()

	dir := t.TempDir()
	srv1, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 1: %v", err)
	}
	srv1.cfBaseURL = cfSrv.URL

	// 1. Primary CF provider save persists across restart without exposing plaintext
	cfgRec := httptest.NewRecorder()
	srv1.handleDNSProviders(cfgRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Primary CF","type":"cloudflare","apiToken":"`+tokenA+`","isDefault":true}`)))
	if cfgRec.Code != http.StatusCreated {
		t.Fatalf("primary provider save failed: %d %s", cfgRec.Code, cfgRec.Body.String())
	}
	var addARes struct {
		Provider protocol.DNSProviderInfo `json:"provider"`
	}
	_ = json.Unmarshal(cfgRec.Body.Bytes(), &addARes)
	idA := addARes.Provider.ID
	if idA == "" {
		t.Fatalf("expected non-empty provider idA, got %+v", addARes.Provider)
	}
	_ = srv1.Close()

	srv2, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 2: %v", err)
	}
	srv2.cfBaseURL = cfSrv.URL

	listRec1 := httptest.NewRecorder()
	srv2.handleDNSProviders(listRec1, httptest.NewRequest(http.MethodGet, "/api/v1/dns-providers", nil))
	if listRec1.Code != http.StatusOK || strings.Contains(listRec1.Body.String(), tokenA) {
		t.Fatalf("GET dns-providers failed or leaked token (%d): %s", listRec1.Code, listRec1.Body.String())
	}
	var listRes1 struct {
		Providers []protocol.DNSProviderInfo `json:"providers"`
	}
	_ = json.Unmarshal(listRec1.Body.Bytes(), &listRes1)
	if len(listRes1.Providers) != 1 || listRes1.Providers[0].ID != idA || !listRes1.Providers[0].IsDefault {
		t.Fatalf("expected persisted primary provider %s, got %+v", idA, listRes1.Providers)
	}

	// 2. Reject unsupported provider type, add second Cloudflare credential & test it
	badTypeRec := httptest.NewRecorder()
	srv2.handleDNSProviders(badTypeRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Ali","type":"alidns","apiToken":"x"}`)))
	if badTypeRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-cloudflare type, got %d", badTypeRec.Code)
	}

	addBRec := httptest.NewRecorder()
	srv2.handleDNSProviders(addBRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Team CF","type":"cloudflare","apiToken":"`+tokenB+`","isDefault":true}`)))
	if addBRec.Code != http.StatusCreated || strings.Contains(addBRec.Body.String(), tokenB) {
		t.Fatalf("add second provider failed or leaked token (%d): %s", addBRec.Code, addBRec.Body.String())
	}
	var addBRes struct {
		Provider protocol.DNSProviderInfo `json:"provider"`
	}
	_ = json.Unmarshal(addBRec.Body.Bytes(), &addBRes)
	idB := addBRes.Provider.ID
	if idB == "" || !addBRes.Provider.IsDefault {
		t.Fatalf("expected second provider default with id, got %+v", addBRes.Provider)
	}

	testBRec := httptest.NewRecorder()
	srv2.handleDNSProviderSubroutes(testBRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers/"+idB+"/test", nil))
	if testBRec.Code != http.StatusOK || !strings.Contains(testBRec.Body.String(), `"zoneCount":1`) || !strings.Contains(testBRec.Body.String(), "team.example.org") {
		t.Fatalf("test provider failed (%d): %s", testBRec.Code, testBRec.Body.String())
	}

	// 3. providerId routing on /api/v1/dns/zones
	zonesBRec := httptest.NewRecorder()
	srv2.handleCloudflareZones(zonesBRec, httptest.NewRequest(http.MethodGet, "/api/v1/dns/zones?providerId="+idB, nil))
	if zonesBRec.Code != http.StatusOK || !strings.Contains(zonesBRec.Body.String(), "team.example.org") {
		t.Fatalf("zones with providerId B failed (%d): %s", zonesBRec.Code, zonesBRec.Body.String())
	}
	zoneToks := snapshotZoneTokens()
	if len(zoneToks) == 0 || zoneToks[len(zoneToks)-1] != tokenB {
		t.Fatalf("expected /zones?providerId=%s to use tokenB, got %v", idB, zoneToks)
	}
	zonesMissingRec := httptest.NewRecorder()
	srv2.handleCloudflareZones(zonesMissingRec, httptest.NewRequest(http.MethodGet, "/api/v1/dns/zones?providerId=missing", nil))
	if zonesMissingRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown providerId, got %d", zonesMissingRec.Code)
	}

	// 4. Issue cert bound to provider B, reload DB, verify export redaction & renew uses tokenB
	srv2.dnsIssuer.DirectoryURL = acmeSrv.URL + "/directory"
	srv2.dnsIssuer.HTTPClient = acmeSrv.Client()
	srv2.dnsIssuer.DNSPropagationWait = -1

	issueRec := httptest.NewRecorder()
	srv2.handleMasterCerts(issueRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs", strings.NewReader(`{"domains":["app.team.example.org"],"dnsProviderId":"`+idB+`"}`)))
	if issueRec.Code != http.StatusCreated {
		t.Fatalf("issue cert with providerId B failed (%d): %s", issueRec.Code, issueRec.Body.String())
	}
	txtToks := snapshotTxtTokens()
	if len(txtToks) == 0 || txtToks[len(txtToks)-1] != tokenB {
		t.Fatalf("expected TXT challenge created using tokenB, got %v", txtToks)
	}
	_ = srv2.Close()

	srv3, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 3: %v", err)
	}
	t.Cleanup(func() { _ = srv3.Close() })
	srv3.cfBaseURL = cfSrv.URL
	srv3.dnsIssuer.DirectoryURL = acmeSrv.URL + "/directory"
	srv3.dnsIssuer.HTTPClient = acmeSrv.Client()
	srv3.dnsIssuer.DNSPropagationWait = -1

	expRec := httptest.NewRecorder()
	srv3.handleStateExport(expRec, httptest.NewRequest(http.MethodGet, "/api/v1/state/export", nil))
	if strings.Contains(expRec.Body.String(), tokenA) || strings.Contains(expRec.Body.String(), tokenB) {
		t.Fatalf("state export leaked DNS provider token!")
	}

	certsRec := httptest.NewRecorder()
	srv3.handleMasterCerts(certsRec, httptest.NewRequest(http.MethodGet, "/api/v1/certs", nil))
	var certsRes struct {
		Certs []protocol.ManagedCertInfo `json:"certs"`
	}
	_ = json.Unmarshal(certsRec.Body.Bytes(), &certsRes)
	if len(certsRes.Certs) != 1 || certsRes.Certs[0].DNSProviderID != idB || certsRes.Certs[0].DNSProviderName != "Team CF" {
		t.Fatalf("expected cert bound to Team CF after restart, got %+v", certsRes.Certs)
	}

	// Auto-renew due cert (<30d left) must use tokenB
	resetTxtTokens()
	srv3.renewDueMasterCerts(context.Background())
	txtToks = snapshotTxtTokens()
	if len(txtToks) == 0 || txtToks[0] != tokenB {
		t.Fatalf("expected auto-renew to use bound provider tokenB, got %v", txtToks)
	}

	// 5. Deleting provider B detaches cert cleanly and promotes cf-default; manual renew falls back to tokenA
	// Also verify PATCH autoRenew/autoSyncNewWorkers is preserved in renew response.
	patchRec := httptest.NewRecorder()
	srv3.handleMasterCertSubroutes(patchRec, httptest.NewRequest(http.MethodPatch, "/api/v1/certs/app.team.example.org", strings.NewReader(`{"autoRenew":false,"autoSyncNewWorkers":true}`)))
	if patchRec.Code != http.StatusOK {
		t.Fatalf("patch cert policy failed (%d): %s", patchRec.Code, patchRec.Body.String())
	}

	delBRec := httptest.NewRecorder()
	srv3.handleDNSProviderSubroutes(delBRec, httptest.NewRequest(http.MethodDelete, "/api/v1/dns-providers/"+idB, nil))
	if delBRec.Code != http.StatusOK || !strings.Contains(delBRec.Body.String(), `"detachedCerts":1`) {
		t.Fatalf("delete provider B failed (%d): %s", delBRec.Code, delBRec.Body.String())
	}

	resetTxtTokens()
	renewFallbackRec := httptest.NewRecorder()
	srv3.handleMasterCertSubroutes(renewFallbackRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/app.team.example.org/renew", nil))
	if renewFallbackRec.Code != http.StatusOK {
		t.Fatalf("manual renew fallback failed (%d): %s", renewFallbackRec.Code, renewFallbackRec.Body.String())
	}
	var renewRes struct {
		Cert protocol.ManagedCertInfo `json:"cert"`
	}
	_ = json.Unmarshal(renewFallbackRec.Body.Bytes(), &renewRes)
	if renewRes.Cert.AutoRenew || !renewRes.Cert.AutoSyncNewWorkers {
		t.Fatalf("expected renew response to preserve autoRenew=false and autoSyncNewWorkers=true, got %+v", renewRes.Cert)
	}
	txtToks = snapshotTxtTokens()
	if len(txtToks) == 0 || txtToks[0] != tokenA {
		t.Fatalf("expected fallback renew to use remaining default tokenA, got %v", txtToks)
	}

	// 6. Updating default DNS provider via PUT /api/v1/dns-providers/:id updates resolved token and hint
	updCfgRec := httptest.NewRecorder()
	srv3.handleDNSProviderSubroutes(updCfgRec, httptest.NewRequest(http.MethodPut, "/api/v1/dns-providers/"+idA, strings.NewReader(`{"apiToken":"`+tokenB+`","isDefault":true}`)))
	if updCfgRec.Code != http.StatusOK {
		t.Fatalf("provider update failed (%d): %s", updCfgRec.Code, updCfgRec.Body.String())
	}
	srv3.mu.RLock()
	_, _, syncedTok, _, tokErr := srv3.resolveCloudflareTokenLocked("", true)
	providersAfterSync := srv3.listDNSProvidersLocked()
	srv3.mu.RUnlock()
	if tokErr != nil || syncedTok != tokenB || len(providersAfterSync) != 1 || providersAfterSync[0].TokenHint != maskSecretToken(tokenB) {
		t.Fatalf("expected provider update to update default tokenHint, got tokErr=%v providers=%+v", tokErr, providersAfterSync)
	}
}

func TestCloudflareDNSBatchEndpoint(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	var lastToken string
	var lastBody map[string]any
	var failUpstream bool
	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastToken = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  map[string]any{"status": "active"},
			})
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/zones/z-1/dns_records/batch" {
			http.NotFound(w, r)
			return
		}
		if failUpstream {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"message": "cf batch error"}}})
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode cf batch body: %v", err)
		}
		lastBody = body
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"result": map[string]any{
				"deletes": []any{},
				"patches": []any{},
				"puts":    []any{},
				"posts":   []any{},
			},
		})
	}))
	defer cfSrv.Close()
	srv.cfBaseURL = cfSrv.URL

	// Configure default provider A and second provider B
	provARec := httptest.NewRecorder()
	srv.handleDNSProviders(provARec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Primary","type":"cloudflare","apiToken":"tok-primary","isDefault":true}`)))
	if provARec.Code != http.StatusCreated {
		t.Fatalf("create provider A failed (%d): %s", provARec.Code, provARec.Body.String())
	}
	provBRec := httptest.NewRecorder()
	srv.handleDNSProviders(provBRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Team","type":"cloudflare","apiToken":"tok-team"}`)))
	if provBRec.Code != http.StatusCreated {
		t.Fatalf("create provider B failed (%d): %s", provBRec.Code, provBRec.Body.String())
	}
	var provBResp struct {
		Provider struct {
			ID string `json:"id"`
		} `json:"provider"`
	}
	_ = json.Unmarshal(provBRec.Body.Bytes(), &provBResp)
	idB := provBResp.Provider.ID

	// 1. Wrong HTTP method -> 405
	getRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(getRec, httptest.NewRequest(http.MethodGet, "/api/v1/dns/zones/z-1/dns/batch", nil))
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /batch, got %d", getRec.Code)
	}

	// 2. Validation failures -> 400
	emptyIDsRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(emptyIDsRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"delete","ids":["  "]}`)))
	if emptyIDsRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty ids, got %d", emptyIDsRec.Code)
	}
	badActRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(badActRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"unknown","ids":["r1"]}`)))
	if badActRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unsupported action, got %d", badActRec.Code)
	}
	badTTLRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(badTTLRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"set_ttl","ids":["r1"],"ttl":30}`)))
	if badTTLRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid ttl=30, got %d", badTTLRec.Code)
	}
	nilTTLRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(nilTTLRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"set_ttl","ids":["r1"]}`)))
	if nilTTLRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing ttl, got %d", nilTTLRec.Code)
	}

	// 3. proxy_on + providerId routing + ID deduplication
	proxyOnRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(proxyOnRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch?providerId="+idB, strings.NewReader(`{"action":"proxy_on","ids":["r1","r1","r2"]}`)))
	if proxyOnRec.Code != http.StatusOK {
		t.Fatalf("proxy_on failed (%d): %s", proxyOnRec.Code, proxyOnRec.Body.String())
	}
	if lastToken != "tok-team" {
		t.Fatalf("expected providerId=%s token tok-team, got %q", idB, lastToken)
	}
	patches, _ := lastBody["patches"].([]any)
	if len(patches) != 2 {
		t.Fatalf("expected 2 deduplicated patches, got %+v", lastBody)
	}
	firstPatch, _ := patches[0].(map[string]any)
	if firstPatch["id"] != "r1" || firstPatch["proxied"] != true {
		t.Fatalf("unexpected proxy_on patch payload: %+v", firstPatch)
	}

	// 4. proxy_off
	proxyOffRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(proxyOffRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"proxy_off","ids":["r3"]}`)))
	if proxyOffRec.Code != http.StatusOK {
		t.Fatalf("proxy_off failed (%d): %s", proxyOffRec.Code, proxyOffRec.Body.String())
	}
	if lastToken != "tok-primary" {
		t.Fatalf("expected default provider token tok-primary, got %q", lastToken)
	}
	patches, _ = lastBody["patches"].([]any)
	if len(patches) != 1 || patches[0].(map[string]any)["proxied"] != false {
		t.Fatalf("unexpected proxy_off patch payload: %+v", lastBody)
	}

	// 5. set_ttl
	ttlRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(ttlRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"set_ttl","ids":["r4"],"ttl":300}`)))
	if ttlRec.Code != http.StatusOK {
		t.Fatalf("set_ttl failed (%d): %s", ttlRec.Code, ttlRec.Body.String())
	}
	patches, _ = lastBody["patches"].([]any)
	if len(patches) != 1 || patches[0].(map[string]any)["ttl"] != float64(300) {
		t.Fatalf("unexpected set_ttl patch payload: %+v", lastBody)
	}

	// 6. delete
	delRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(delRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"delete","ids":["r5","r6"]}`)))
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete failed (%d): %s", delRec.Code, delRec.Body.String())
	}
	deletes, _ := lastBody["deletes"].([]any)
	if len(deletes) != 2 || deletes[0].(map[string]any)["id"] != "r5" || deletes[1].(map[string]any)["id"] != "r6" {
		t.Fatalf("unexpected delete payload: %+v", lastBody)
	}

	// 7. Upstream failure maps cleanly to 502
	failUpstream = true
	errRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(errRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/batch", strings.NewReader(`{"action":"delete","ids":["r5"]}`)))
	if errRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream failure, got %d (%s)", errRec.Code, errRec.Body.String())
	}
}

func TestCloudflareDNSImportExportEndpoints(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	var lastToken string
	var failUpstream bool
	var capturedFilename string
	var capturedContent string
	var capturedProxied string

	cfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastToken = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  map[string]any{"status": "active"},
			})
			return
		}
		if failUpstream {
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"message": "upstream failure"}}})
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z-1/dns_records/export":
			_, _ = w.Write([]byte("example.com.\t1\tIN\tA\t1.2.3.4\n"))
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z-1/dns_records/import":
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				t.Fatalf("ParseMultipartForm: %v", err)
			}
			capturedProxied = r.FormValue("proxied")
			file, header, err := r.FormFile("file")
			if err != nil {
				t.Fatalf("FormFile: %v", err)
			}
			defer file.Close()
			raw, _ := io.ReadAll(file)
			capturedFilename = header.Filename
			capturedContent = string(raw)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"recs_added":           2,
					"total_records_parsed": 3,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer cfSrv.Close()
	srv.cfBaseURL = cfSrv.URL

	provARec := httptest.NewRecorder()
	srv.handleDNSProviders(provARec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Primary","type":"cloudflare","apiToken":"tok-primary","isDefault":true}`)))
	if provARec.Code != http.StatusCreated {
		t.Fatalf("create provider A failed (%d): %s", provARec.Code, provARec.Body.String())
	}
	provBRec := httptest.NewRecorder()
	srv.handleDNSProviders(provBRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns-providers", strings.NewReader(`{"name":"Team","type":"cloudflare","apiToken":"tok-team"}`)))
	if provBRec.Code != http.StatusCreated {
		t.Fatalf("create provider B failed (%d): %s", provBRec.Code, provBRec.Body.String())
	}
	var provBResp struct {
		Provider struct {
			ID string `json:"id"`
		} `json:"provider"`
	}
	_ = json.Unmarshal(provBRec.Body.Bytes(), &provBResp)
	idB := provBResp.Provider.ID

	// 1. Method validation -> 405
	postExport := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(postExport, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/export", nil))
	if postExport.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST /export, got %d", postExport.Code)
	}
	getImport := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(getImport, httptest.NewRequest(http.MethodGet, "/api/v1/dns/zones/z-1/dns/import", nil))
	if getImport.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /import, got %d", getImport.Code)
	}

	// 2. Empty BIND content -> 400
	emptyImport := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(emptyImport, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/import", strings.NewReader(`{"content":"   ","proxied":true}`)))
	if emptyImport.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty BIND import, got %d", emptyImport.Code)
	}

	// 3. Export with ?providerId= routing
	expRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(expRec, httptest.NewRequest(http.MethodGet, "/api/v1/dns/zones/z-1/dns/export?providerId="+idB, nil))
	if expRec.Code != http.StatusOK {
		t.Fatalf("export failed (%d): %s", expRec.Code, expRec.Body.String())
	}
	if lastToken != "tok-team" {
		t.Fatalf("expected providerId=%s token tok-team, got %q", idB, lastToken)
	}
	var expBody struct {
		Success bool   `json:"success"`
		Content string `json:"content"`
	}
	_ = json.Unmarshal(expRec.Body.Bytes(), &expBody)
	if !expBody.Success || !strings.Contains(expBody.Content, "1.2.3.4") {
		t.Fatalf("unexpected export body: %+v", expBody)
	}

	// 4. Import forwarding multipart payload with default provider
	impRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(impRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/import", strings.NewReader(`{"filename":"example.com.txt","content":"www 300 IN A 5.6.7.8\n","proxied":true}`)))
	if impRec.Code != http.StatusOK {
		t.Fatalf("import failed (%d): %s", impRec.Code, impRec.Body.String())
	}
	if lastToken != "tok-primary" || capturedFilename != "example.com.txt" || capturedProxied != "true" || !strings.Contains(capturedContent, "5.6.7.8") {
		t.Fatalf("unexpected import forward: token=%q file=%q proxied=%q body=%q", lastToken, capturedFilename, capturedProxied, capturedContent)
	}
	var impBody struct {
		Success            bool `json:"success"`
		RecsAdded          int  `json:"recsAdded"`
		TotalRecordsParsed int  `json:"totalRecordsParsed"`
	}
	_ = json.Unmarshal(impRec.Body.Bytes(), &impBody)
	if !impBody.Success || impBody.RecsAdded != 2 || impBody.TotalRecordsParsed != 3 {
		t.Fatalf("unexpected import response: %+v", impBody)
	}

	// 5. Upstream error -> 502
	failUpstream = true
	expErrRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(expErrRec, httptest.NewRequest(http.MethodGet, "/api/v1/dns/zones/z-1/dns/export", nil))
	if expErrRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on export upstream error, got %d", expErrRec.Code)
	}
	impErrRec := httptest.NewRecorder()
	srv.handleCloudflareZoneSubroutes(impErrRec, httptest.NewRequest(http.MethodPost, "/api/v1/dns/zones/z-1/dns/import", strings.NewReader(`{"content":"www 300 IN A 5.6.7.8","proxied":false}`)))
	if impErrRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on import upstream error, got %d", impErrRec.Code)
	}
}

func TestDurableCertSyncPushAllWorkerDeletePruneAndSANMatch(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 1: %v", err)
	}

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "w-online",
		Name:       "Online-1",
		PublicHost: "198.51.100.1",
	})
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "w-offline",
		Name:       "Offline-1",
		PublicHost: "198.51.100.2",
	})
	// Mark w-offline as offline
	testSetWorkerOnline(t, srv, "w-offline", false)
	srv.mu.Lock()
	srv.state.Workers["w-offline"].Online = false
	srv.state.Workers["w-offline"].LastSeen = time.Now().Add(-10 * time.Minute)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	certPEM, keyPEM := generateTestCertPEM(t, 60*24*time.Hour, "san.example.com", "alt.example.com", "*.sub.example.com")

	if _, err := srv.certStore.InstallCertPEM("san.example.com", certPEM, keyPEM); err != nil {
		t.Fatalf("InstallCertPEM: %v", err)
	}

	// Push all twice: must include offline worker AND deduplicate pending commands
	for attempt := 0; attempt < 2; attempt++ {
		pushRec := httptest.NewRecorder()
		srv.handleMasterCertSubroutes(pushRec, httptest.NewRequest(http.MethodPost, "/api/v1/certs/san.example.com/push", strings.NewReader(`{"all":true}`)))
		if pushRec.Code != http.StatusOK {
			t.Fatalf("push attempt %d failed: %d %s", attempt+1, pushRec.Code, pushRec.Body.String())
		}
		var pushBody struct {
			Success         bool     `json:"success"`
			PushedWorkerIDs []string `json:"pushedWorkerIds"`
		}
		_ = json.Unmarshal(pushRec.Body.Bytes(), &pushBody)
		if !pushBody.Success || len(pushBody.PushedWorkerIDs) != 2 {
			t.Fatalf("expected pushAll to include both online and offline workers, got %+v", pushBody)
		}
	}

	srv.mu.RLock()
	if len(srv.pendingCommands["w-offline"]) != 1 {
		srv.mu.RUnlock()
		t.Fatalf("expected deduplicated pendingCommands[w-offline] len=1, got %d", len(srv.pendingCommands["w-offline"]))
	}
	srv.mu.RUnlock()

	// Reopen MasterServer on same DB/certsDir -> durable pending_cert_syncs survives restart
	_ = srv.Close()
	srv2, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 2: %v", err)
	}
	hbOffline := testWorkerHeartbeatSnapshot(t, srv2, protocol.WorkerHeartbeatRequest{ID: "w-offline"})
	if len(hbOffline.Commands) != 1 || hbOffline.Commands[0].Action != "sync_cert" || hbOffline.Commands[0].Domain != "san.example.com" || hbOffline.Commands[0].CertPEM == "" {
		_ = srv2.Close()
		t.Fatalf("expected durable sync_cert delivered after Master restart, got %+v", hbOffline.Commands)
	}

	// Persist cleared pending state and reopen again -> no duplicate delivery
	srv2.mu.Lock()
	if err := srv2.saveStateLocked(); err != nil {
		srv2.mu.Unlock()
		_ = srv2.Close()
		t.Fatalf("saveStateLocked after drain: %v", err)
	}
	srv2.mu.Unlock()
	_ = srv2.Close()

	srv3, err := NewMasterServer("worker-tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer 3: %v", err)
	}
	t.Cleanup(func() { _ = srv3.Close() })
	hbOffline2 := testWorkerHeartbeatSnapshot(t, srv3, protocol.WorkerHeartbeatRequest{ID: "w-offline"})
	if len(hbOffline2.Commands) != 0 {
		t.Fatalf("expected 0 pending commands after cleared persistence, got %+v", hbOffline2.Commands)
	}

	// Delete w-offline -> pruned from ManagedCerts[*].TargetWorkerIDs
	delRec := httptest.NewRecorder()
	srv3.handleWorkerSubroutes(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/workers/w-offline", nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete w-offline failed: %d %s", delRec.Code, delRec.Body.String())
	}
	srv3.mu.RLock()
	targets := append([]string(nil), srv3.state.ManagedCerts["san.example.com"].TargetWorkerIDs...)
	srv3.mu.RUnlock()
	if len(targets) != 1 || targets[0] != "w-online" {
		t.Fatalf("expected w-offline pruned from ManagedCerts TargetWorkerIDs, got %v", targets)
	}

	// SAN matching assertions (exact secondary SAN, wildcard secondary SAN, and wildcard+apex empty SNI)
	wkSAN := &protocol.WorkerInfo{
		ID: "wk-san",
		Certs: []protocol.CertInfo{
			{
				Domain:   "san.example.com",
				DNSNames: []string{"san.example.com", "alt.example.com", "*.sub.example.com"},
				CertFile: "/tmp/c.pem",
				KeyFile:  "/tmp/k.pem",
				DaysLeft: 60,
			},
		},
	}
	if c, sni, reason := matchWorkerCert(wkSAN, "alt.example.com"); c == nil || sni != "alt.example.com" || reason != "" {
		t.Fatalf("expected secondary exact SAN match, got c=%+v sni=%q reason=%q", c, sni, reason)
	}
	if c, sni, reason := matchWorkerCert(wkSAN, "api.sub.example.com"); c == nil || sni != "api.sub.example.com" || reason != "" {
		t.Fatalf("expected secondary wildcard SAN match, got c=%+v sni=%q reason=%q", c, sni, reason)
	}
	wkWildApex := &protocol.WorkerInfo{
		ID: "wk-wild-apex",
		Certs: []protocol.CertInfo{
			{
				Domain:   "*.example.com",
				DNSNames: []string{"*.example.com", "example.com"},
				CertFile: "/tmp/c.pem",
				KeyFile:  "/tmp/k.pem",
				DaysLeft: 60,
			},
		},
	}
	if c, sni, reason := matchWorkerCert(wkWildApex, ""); c == nil || sni != "example.com" || reason != "" {
		t.Fatalf("expected empty SNI to match non-wildcard SAN apex example.com, got c=%+v sni=%q reason=%q", c, sni, reason)
	}
}
