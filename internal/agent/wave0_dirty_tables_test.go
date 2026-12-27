package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestWave0DirtyTables_WorkerDeletePrunesManagedCerts(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "wk-cert-del",
		Name:       "CertDelWorker",
		PublicHost: "198.51.100.11",
	})

	srv.mu.Lock()
	srv.state.ManagedCerts["example.com"] = &managedCertRecord{
		Domain:          "example.com",
		Method:          "dns-01",
		TargetWorkerIDs: []string{"wk-cert-del", "wk-other"},
		UpdatedAt:       time.Now().UTC().Format(time.RFC3339),
	}
	srv.markDirtyTablesLocked(tableManagedCerts)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/workers/wk-cert-del", nil)
	rec := httptest.NewRecorder()
	srv.handleWorkerDelete(rec, req, "wk-cert-del")
	if rec.Code != http.StatusOK {
		t.Fatalf("handleWorkerDelete failed: %d %s", rec.Code, rec.Body.String())
	}
	_ = srv.Close()

	srv2, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("reopen MasterServer: %v", err)
	}
	defer srv2.Close()

	srv2.mu.RLock()
	meta := srv2.state.ManagedCerts["example.com"]
	srv2.mu.RUnlock()
	if meta == nil {
		t.Fatalf("expected managed cert to remain")
	}
	if slices.Contains(meta.TargetWorkerIDs, "wk-cert-del") {
		t.Fatalf("expected deleted worker pruned from persisted managed cert targets, got %v", meta.TargetWorkerIDs)
	}
}

func TestWave0DirtyTables_RelayCreateUpdateDeletePersistsWorkerState(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{ID: "wk-entry", Name: "Entry", PublicHost: "198.51.100.21"})
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{ID: "wk-land", Name: "Land", PublicHost: "198.51.100.22"})

	// 1. Create relayed inbound via HTTP handler.
	enabledTrue := true
	createBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID:            "wk-entry",
		Protocol:            "vless",
		Port:                40443,
		Enabled:             &enabledTrue,
		Remark:              "RelayEntry",
		RelayTargetWorkerID: "wk-land",
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(createBody))
	recCreate := httptest.NewRecorder()
	srv.handleInbounds(recCreate, reqCreate)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create relayed inbound failed: %d %s", recCreate.Code, recCreate.Body.String())
	}
	var createdResp struct {
		Inbound struct {
			ID string `json:"id"`
		} `json:"inbound"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &createdResp); err != nil || createdResp.Inbound.ID == "" {
		t.Fatalf("decode created inbound id failed: %v %s", err, recCreate.Body.String())
	}
	entryInboundID := createdResp.Inbound.ID
	_ = srv.Close()

	srv2, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("reopen 1: %v", err)
	}
	srv2.mu.RLock()
	rulesAfterCreate := append([]protocol.RoutingRuleSpec(nil), srv2.state.Rules["wk-entry"]...)
	obsAfterCreate := append([]protocol.OutboundSpec(nil), srv2.state.Outbounds["wk-entry"]...)
	inboundsCount := len(srv2.state.Inbounds)
	srv2.mu.RUnlock()
	if len(rulesAfterCreate) == 0 || len(obsAfterCreate) == 0 || inboundsCount < 2 {
		t.Fatalf("expected relay rules (%d), outbounds (%d), and landing inbound (%d) persisted", len(rulesAfterCreate), len(obsAfterCreate), inboundsCount)
	}

	// 2. Delete relayed inbound and verify relay rule removal persists.
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/inbounds/"+entryInboundID, nil)
	recDel := httptest.NewRecorder()
	srv2.handleInboundSubroutes(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("delete relayed inbound failed: %d %s", recDel.Code, recDel.Body.String())
	}
	_ = srv2.Close()

	srv3, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("reopen 2: %v", err)
	}
	defer srv3.Close()
	srv3.mu.RLock()
	rulesAfterDelete := srv3.state.Rules["wk-entry"]
	srv3.mu.RUnlock()
	for _, r := range rulesAfterDelete {
		if r.ID == "rule-relay-"+entryInboundID {
			t.Fatalf("expected relay rule removed in SQLite after inbound delete, still found %+v", r)
		}
	}
}

func TestWave0DirtyTables_DialCreateClearsRevokedWorkerInDB(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}

	srv.mu.Lock()
	if srv.state.RevokedWorkers == nil {
		srv.state.RevokedWorkers = make(map[string]int64)
	}
	srv.state.RevokedWorkers["dial-recreate"] = time.Now().UnixMilli()
	srv.markDirtyTablesLocked(tableKVConfig)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	body, _ := json.Marshal(protocol.UpsertDialWorkerRequest{
		ID:           "dial-recreate",
		Name:         "DialRecreated",
		PublicHost:   "dial.example.com",
		DialEndpoint: "https://dial.example.com:8443",
		Token:        "tok-123",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workers/dial", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.handleWorkerCreateDial(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("handleWorkerCreateDial failed: %d %s", rec.Code, rec.Body.String())
	}
	_ = srv.Close()

	srv2, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer srv2.Close()

	srv2.mu.RLock()
	_, stillRevoked := srv2.state.RevokedWorkers["dial-recreate"]
	srv2.mu.RUnlock()
	if stillRevoked {
		t.Fatalf("expected recreated dial worker cleared from persisted RevokedWorkers")
	}
}

func TestWave0DirtyTables_IPLimitDisablePersistsDirtyUser(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	srv.mu.Lock()
	srv.state.Workers["wk-ip"] = &protocol.WorkerInfo{
		ID:             "wk-ip",
		Name:           "IPWorker",
		PublicHost:     "198.51.100.31",
		Online:         true,
		ConnectionMode: "pull",
		LastSeen:       time.Now(),
	}
	srv.state.Inbounds["ib-ip"] = &protocol.InboundSpec{
		ID:       "ib-ip",
		WorkerID: "wk-ip",
		Tag:      "vless-443",
		Protocol: "vless",
		Port:     443,
		Enabled:  true,
	}
	srv.state.Users["u-ip"] = &protocol.UserSpec{
		ID:           "u-ip",
		Email:        "maxip@example.com",
		Enable:       true,
		MaxOnlineIPs: 1,
		MaxIPAction:  "disable",
	}
	srv.markDirtyTablesLocked(tableWorkers | tableInbounds | tableUsers)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked: %v", err)
	}
	srv.mu.Unlock()

	testBindUsersToAllInbounds(t, srv, "u-ip")
	testSetWorkerOnline(t, srv, "wk-ip", true)

	srv.mu.Lock()
	hb := &protocol.WorkerHeartbeatRequest{
		ID: "wk-ip",
		OnlineUserIPs: map[string][]string{
			"u-ip": {"1.1.1.1", "2.2.2.2"},
		},
	}
	srv.workerOnlineUserIPs["wk-ip"] = hb.OnlineUserIPs
	now := time.Now()
	var alerts []heartbeatPendingAlert
	// Two consecutive strikes trigger disable.
	srv.evaluateWorkerOnlineIPLimitsLocked(hb, now, nil, &alerts)
	srv.evaluateWorkerOnlineIPLimitsLocked(hb, now.Add(5*time.Second), nil, &alerts)

	enabledAfter := srv.state.Users["u-ip"].Enable
	dirtyUser := srv.dirtyUsers["u-ip"]
	if enabledAfter || !dirtyUser {
		srv.mu.Unlock()
		t.Fatalf("expected user disabled (%v) and dirtyUsers marked (%v)", enabledAfter, dirtyUser)
	}
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("saveStateLocked after disable: %v", err)
	}
	srv.mu.Unlock()
	_ = srv.Close()

	srv2, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer srv2.Close()
	srv2.mu.RLock()
	persistedEnable := srv2.state.Users["u-ip"].Enable
	srv2.mu.RUnlock()
	if persistedEnable {
		t.Fatalf("expected user Enable=false persisted across reopen")
	}
}

func TestWave0RollbackWithCanceledContextStillReloadsDB(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("wk", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	srv.mu.Lock()
	srv.state.Users["u-rb"] = &protocol.UserSpec{ID: "u-rb", Email: "before@example.com", Enable: true}
	srv.markDirtyTablesLocked(tableUsers)
	if err := srv.saveStateLocked(); err != nil {
		srv.mu.Unlock()
		t.Fatalf("seed user: %v", err)
	}
	srv.desiredConfigs["wk-stale"] = &desiredWorkerConfig{hash: "stale-hash"}
	srv.desiredGen["wk-stale"] = 99
	srv.activeSnapshot["wk-stale"] = "stale-sig"

	// Mutate state in memory, then save with an already-canceled request context.
	srv.state.Users["u-rb"].Email = "mutated@example.com"
	srv.markDirtyTablesLocked(tableUsers)
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	err = srv.saveStateWithContextLocked(canceledCtx)
	if err == nil {
		srv.mu.Unlock()
		t.Fatalf("expected saveStateWithContextLocked to fail on canceled context")
	}
	restoredEmail := srv.state.Users["u-rb"].Email
	_, hasDesired := srv.desiredConfigs["wk-stale"]
	_, hasGen := srv.desiredGen["wk-stale"]
	_, hasSig := srv.activeSnapshot["wk-stale"]
	srv.mu.Unlock()

	if restoredEmail != "before@example.com" {
		t.Fatalf("expected rollback reload despite canceled ctx, got %q", restoredEmail)
	}
	if hasDesired || hasGen || hasSig {
		t.Fatalf("expected derived worker caches cleared after rollback, got desired=%v gen=%v sig=%v", hasDesired, hasGen, hasSig)
	}
}
