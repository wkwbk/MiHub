package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/singboxcfg"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestAuthMatrixRecursiveSubProfilesAndProfileExpiry(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	ctx := context.Background()
	srv.mu.Lock()
	srv.state.Workers["wk-jp"] = &protocol.WorkerInfo{
		ID: "wk-jp", Name: "Tokyo", Region: "JP", Tags: []string{"JP"}, PublicHost: "jp.example.com",
	}
	srv.state.Workers["wk-us"] = &protocol.WorkerInfo{
		ID: "wk-us", Name: "LA", Region: "US", Tags: []string{"US"}, PublicHost: "us.example.com",
	}
	srv.state.Inbounds["ib-jp"] = &protocol.InboundSpec{
		ID: "ib-jp", WorkerID: "wk-jp", Core: "xray", Protocol: "vless", Tag: "vless-443",
		Remark: "JP VLESS", Port: 443, Enabled: true,
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.state.Inbounds["ib-us"] = &protocol.InboundSpec{
		ID: "ib-us", WorkerID: "wk-us", Core: "sing-box", Protocol: "hysteria2", Tag: "hy2-8443",
		Remark: "US HY2", Port: 8443, Enabled: true,
	}
	srv.mu.Unlock()

	nowMs := time.Now().UnixMilli()
	alice, err := srv.CreateMemberUser(ctx, protocol.UpsertUserRequest{
		Email:      "alice@example.com",
		Enable:     boolPtr(true),
		ExpiryTime: nowMs + 10_000,
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}
	pubUser, err := srv.CreateMemberUser(ctx, protocol.UpsertUserRequest{
		Kind:   protocol.UserKindPublic,
		Email:  "public-ro",
		Enable: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateMemberUser public: %v", err)
	}

	// Parent A (member alice + public user) nests Child B (matches JP); also inject cycle B -> A to verify cycle safety.
	changed, err := srv.SyncProfileBindings(ctx, []protocol.ProfileAuthBinding{
		{
			ProfileID:     "prof-parent",
			Enabled:       true,
			MemberIDs:     []string{alice.ID, pubUser.ID},
			SubProfileIDs: []string{"prof-child"},
		},
		{
			ProfileID: "prof-child",
			Enabled:   true,
			SelfHostedSource: protocol.ProfileSelfHostedSource{
				Enabled:    true,
				Mode:       protocol.SelfHostedModeSelector,
				WorkerTags: []string{"JP"},
			},
			SubProfileIDs: []string{"prof-parent"}, // intentional cycle
		},
	})
	if err != nil {
		t.Fatalf("SyncProfileBindings: %v", err)
	}
	// Only wk-jp should have changed; wk-us untouched.
	if len(changed) != 1 || changed[0] != "wk-jp" {
		t.Fatalf("expected only wk-jp bumped, got %+v", changed)
	}

	// Verify Xray config contains alice's immutable TelemetryKey (not mutable Email) and excludes public user.
	srv.mu.RLock()
	matJP := srv.materializeInboundLocked(srv.state.Inbounds["ib-jp"], time.Now())
	srv.mu.RUnlock()
	xrayJSON, err := xraycfg.RenderXrayConfigFull([]protocol.InboundSpec{matJP}, nil, nil, nil, nil, nowMs)
	if err != nil {
		t.Fatalf("RenderXrayConfig: %v", err)
	}
	if !strings.Contains(xrayJSON, alice.EffectiveTelemetryKey()) {
		t.Fatalf("expected Xray config to use immutable TelemetryKey %q, got:\n%s", alice.EffectiveTelemetryKey(), xrayJSON)
	}
	if strings.Contains(xrayJSON, pubUser.EffectiveTelemetryKey()) {
		t.Fatalf("expected public user %q to never be injected into Xray config", pubUser.EffectiveTelemetryKey())
	}

	// Rename alice's email -> Xray config client email field must remain stable (immutable TelemetryKey).
	renamed, found, err := srv.UpdateMemberUser(ctx, alice.ID, protocol.UpsertUserRequest{
		Email:      "alice-new-name@example.com",
		ExpiryTime: alice.ExpiryTime,
	})
	if err != nil || !found || renamed.EffectiveTelemetryKey() != alice.EffectiveTelemetryKey() {
		t.Fatalf("rename broke telemetryKey: found=%v err=%v before=%q after=%q", found, err, alice.EffectiveTelemetryKey(), renamed.EffectiveTelemetryKey())
	}
	srv.mu.RLock()
	matJPAfterRename := srv.materializeInboundLocked(srv.state.Inbounds["ib-jp"], time.Now())
	srv.mu.RUnlock()
	xrayJSONAfter, _ := xraycfg.RenderXrayConfigFull([]protocol.InboundSpec{matJPAfterRename}, nil, nil, nil, nil, nowMs)
	if xrayJSON != xrayJSONAfter {
		t.Fatalf("expected identical Xray JSON after member email rename (zero rmu/adu churn)")
	}

	// Update Child B selector to include US -> wk-us MUST bump and Sing-box config must contain alice's TelemetryKey.
	changed2, err := srv.SyncProfileBindings(ctx, []protocol.ProfileAuthBinding{
		{
			ProfileID:     "prof-parent",
			Enabled:       true,
			MemberIDs:     []string{alice.ID, pubUser.ID},
			SubProfileIDs: []string{"prof-child"},
		},
		{
			ProfileID: "prof-child",
			Enabled:   true,
			SelfHostedSource: protocol.ProfileSelfHostedSource{
				Enabled:    true,
				Mode:       protocol.SelfHostedModeSelector,
				WorkerTags: []string{"JP", "US"},
			},
		},
	})
	if err != nil || len(changed2) != 1 || changed2[0] != "wk-us" {
		t.Fatalf("expected only wk-us bumped when child expanded to US, got %+v err=%v", changed2, err)
	}
	srv.mu.RLock()
	matUS := srv.materializeInboundLocked(srv.state.Inbounds["ib-us"], time.Now())
	srv.mu.RUnlock()
	sbJSON, err := singboxcfg.RenderSingboxConfigFullAt([]protocol.InboundSpec{matUS}, nil, nil, nil, nil, nowMs)
	if err != nil {
		t.Fatalf("RenderSingboxConfigFullAt: %v", err)
	}
	if !strings.Contains(sbJSON, alice.EffectiveTelemetryKey()) {
		t.Fatalf("expected Sing-box config to contain immutable TelemetryKey %q, got:\n%s", alice.EffectiveTelemetryKey(), sbJSON)
	}

	// Advance clock past prof-parent's ExpiresAtMs -> lifecycle tick must detect signature change and bump both workers.
	srv.mu.RLock()
	genJPBefore := srv.desiredGen["wk-jp"]
	genUSBefore := srv.desiredGen["wk-us"]
	srv.mu.RUnlock()

	srv.mu.Lock()
	srv.runLifecycleTickLocked(time.UnixMilli(nowMs + 20_000))
	genJPAfter := srv.desiredGen["wk-jp"]
	genUSAfter := srv.desiredGen["wk-us"]
	srv.mu.Unlock()
	if genJPAfter <= genJPBefore || genUSAfter <= genUSBefore {
		t.Fatalf("expected lifecycle tick to invalidate both workers on parent profile expiry: jp %d->%d us %d->%d", genJPBefore, genJPAfter, genUSBefore, genUSAfter)
	}
}

func TestTelemetryKeyRenameContinuityCrossTrafficAndGracefulShutdownFlush(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "mihub.db")
	database, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}

	srv, err := NewMasterServerWithDB(database, "test-token", "", tmpDir)
	if err != nil {
		t.Fatalf("NewMasterServerWithDB: %v", err)
	}

	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{ID: "wk-1", Name: "Edge-1", Region: "JP", PublicHost: "edge1.example.com"}
	srv.state.Inbounds["ib-xray"] = &protocol.InboundSpec{
		ID: "ib-xray", WorkerID: "wk-1", Core: "xray", Protocol: "vless", Tag: "vless-443", Remark: "VLESS", Port: 443, Enabled: true,
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.state.Inbounds["ib-sb"] = &protocol.InboundSpec{
		ID: "ib-sb", WorkerID: "wk-1", Core: "sing-box", Protocol: "hysteria2", Tag: "hy2-8443", Remark: "HY2", Port: 8443, Enabled: true,
	}
	srv.mu.Unlock()

	bob, err := srv.CreateMemberUser(ctx, protocol.UpsertUserRequest{
		Email:  "bob@example.com",
		Enable: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}
	_, err = srv.SyncProfileBindings(ctx, []protocol.ProfileAuthBinding{
		{
			ProfileID:        "prof-1",
			Enabled:          true,
			MemberIDs:        []string{bob.ID},
			SelfHostedSource: protocol.ProfileSelfHostedSource{Enabled: true, Mode: protocol.SelfHostedModeAll},
		},
	})
	if err != nil {
		t.Fatalf("SyncProfileBindings: %v", err)
	}

	// Rename bob's email before telemetry arrives.
	if _, _, err := srv.UpdateMemberUser(ctx, bob.ID, protocol.UpsertUserRequest{Email: "bob-renamed@example.com"}); err != nil {
		t.Fatalf("rename bob: %v", err)
	}

	// Report combined telemetry: Sing-box explicit UserInbounds (100/200) + Xray remainder in Users (total 400/700 -> rem 300/500).
	tKey := bob.EffectiveTelemetryKey()
	if err := srv.processWorkerTelemetry(&protocol.WorkerHeartbeatRequest{
		ID: "wk-1",
		Traffic: &protocol.TrafficReport{
			Users: map[string]protocol.TrafficCounter{
				tKey: {Up: 400, Down: 700},
			},
			UserInbounds: map[string]protocol.TrafficCounter{
				tKey + "|hy2-8443": {Up: 100, Down: 200},
			},
		},
	}); err != nil {
		t.Fatalf("processWorkerTelemetry: %v", err)
	}

	// Verify in-memory user total attributed accurately despite email rename.
	snap, ok := srv.GetUserSnapshot(bob.ID)
	if !ok || snap.Up != 400 || snap.Down != 700 {
		t.Fatalf("expected bob traffic 400/700 after rename, got ok=%v up=%d down=%d", ok, snap.Up, snap.Down)
	}

	// Graceful Close() MUST flush dirtyMemberTraffic to agent_member_traffic_history without waiting for 30s ticker.
	if err := srv.Close(); err != nil {
		t.Fatalf("srv.Close: %v", err)
	}
	_ = database.Close()

	// Reopen DB and verify persisted cross-dimensional traffic buckets.
	reopened, err := db.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer reopened.Close()
	dataRepo := repo.NewDataRepo(reopened)
	hist, err := dataRepo.QueryMemberTrafficHistory(ctx, bob.ID, "")
	if err != nil {
		t.Fatalf("QueryMemberTrafficHistory: %v", err)
	}
	byIb := make(map[string]repo.MemberTrafficRecord)
	for _, h := range hist {
		byIb[h.InboundID] = h
	}
	if byIb["ib-sb"].Up != 100 || byIb["ib-sb"].Down != 200 {
		raw, _ := json.Marshal(hist)
		t.Fatalf("expected ib-sb bucket (100/200), got %s", string(raw))
	}
	// Because bob matches 2 inbounds on wk-1 (ib-xray + ib-sb), Xray remainder falls back to worker-level inbound_id="".
	if byIb[""].Up != 300 || byIb[""].Down != 500 {
		raw, _ := json.Marshal(hist)
		t.Fatalf("expected worker-level remainder bucket (300/500), got %s", string(raw))
	}
}
