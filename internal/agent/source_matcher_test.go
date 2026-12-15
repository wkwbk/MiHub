package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestMatchInboundBySourceMatrixAndAuthVsRender(t *testing.T) {
	nowMs := time.Now().UnixMilli()
	wkJP := &protocol.WorkerInfo{
		ID: "wk-jp", Name: "Tokyo", Region: "JP",
		Tags: []string{"JP", "Home", "LowLatency"}, PublicHost: "jp.example.com",
	}
	wkUS := &protocol.WorkerInfo{
		ID: "wk-us", Name: "LA", Region: "US",
		Tags: []string{"US", "IDC"}, PublicHost: "us.example.com",
	}
	ibVless := &protocol.InboundSpec{
		ID: "ib-vless", WorkerID: "wk-jp", Core: "xray", Protocol: "vless",
		Tag: "vless-443", Remark: "JP VLESS", Port: 443, Enabled: true,
		Tags: []string{"Primary", "TLS"},
	}
	ibHy2 := &protocol.InboundSpec{
		ID: "ib-hy2", WorkerID: "wk-jp", Core: "sing-box", Protocol: "hysteria2",
		Tag: "hy2-8443", Remark: "JP HY2", Port: 8443, Enabled: true,
		Tags: []string{"Fast"},
	}
	ibWG := &protocol.InboundSpec{
		ID: "ib-wg", WorkerID: "wk-us", Core: "xray", Protocol: "wireguard",
		Tag: "wg-51820", Remark: "US WG", Port: 51820, Enabled: true,
	}
	ibRelay := &protocol.InboundSpec{
		ID: "ib-relay", WorkerID: "wk-jp", Core: "xray", Protocol: "vless",
		Tag: "relay-in-1", Remark: "Internal Relay", Port: 20001, Enabled: true,
	}

	// 1. Auth vs Render offline difference (Constraint #4).
	srcSkipOffline := protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
	}
	if !MatchInboundBySource(wkJP, ibVless, srcSkipOffline, InboundMatchAuth, false, nowMs) {
		t.Fatalf("Auth mode MUST match offline worker even when SkipOfflineWorkers=true")
	}
	if MatchInboundBySource(wkJP, ibVless, srcSkipOffline, InboundMatchRender, false, nowMs) {
		t.Fatalf("Render mode MUST skip offline worker when SkipOfflineWorkers=true")
	}
	if !MatchInboundBySource(wkJP, ibVless, srcSkipOffline, InboundMatchRender, true, nowMs) {
		t.Fatalf("Render mode MUST match online worker")
	}
	if MatchInboundBySource(wkJP, ibRelay, srcSkipOffline, InboundMatchAuth, true, nowMs) {
		t.Fatalf("Internal relay inbound must never match")
	}

	// 2. tagMatchMode: "any" vs "all" on workerTags & inboundTags.
	srcTagsAny := protocol.ProfileSelfHostedSource{
		Enabled:      true,
		Mode:         protocol.SelfHostedModeSelector,
		WorkerTags:   []string{"jp", "NonExistent"},
		TagMatchMode: protocol.TagMatchModeAny,
	}
	if !MatchInboundBySource(wkJP, ibVless, srcTagsAny, InboundMatchRender, true, nowMs) {
		t.Fatalf("tagMatchMode=any should match when at least one tag hits")
	}
	srcTagsAllMiss := srcTagsAny
	srcTagsAllMiss.TagMatchMode = protocol.TagMatchModeAll
	if MatchInboundBySource(wkJP, ibVless, srcTagsAllMiss, InboundMatchRender, true, nowMs) {
		t.Fatalf("tagMatchMode=all should NOT match when one required workerTag is missing")
	}
	srcTagsAllHit := protocol.ProfileSelfHostedSource{
		Enabled:      true,
		Mode:         protocol.SelfHostedModeSelector,
		WorkerTags:   []string{"jp", "home"},
		InboundTags:  []string{"primary", "tls"},
		TagMatchMode: protocol.TagMatchModeAll,
		Protocols:    []string{"vless"},
		Cores:        []string{"xray"},
		Regions:      []string{"jp"},
	}
	if !MatchInboundBySource(wkJP, ibVless, srcTagsAllHit, InboundMatchRender, true, nowMs) {
		t.Fatalf("tagMatchMode=all + multi-dimension AND should match ibVless")
	}
	if MatchInboundBySource(wkJP, ibHy2, srcTagsAllHit, InboundMatchRender, true, nowMs) {
		t.Fatalf("ibHy2 should not match vless/xray/primary+tls selector")
	}

	// 3. excludeInboundIds & includeClientless=false.
	falseVal := false
	srcNoWG := protocol.ProfileSelfHostedSource{
		Enabled:           true,
		Mode:              protocol.SelfHostedModeAll,
		IncludeClientless: &falseVal,
		ExcludeInboundIDs: []string{"ib-vless"},
	}
	if MatchInboundBySource(wkUS, ibWG, srcNoWG, InboundMatchRender, true, nowMs) {
		t.Fatalf("WireGuard should be excluded when includeClientless=false")
	}
	if MatchInboundBySource(wkJP, ibVless, srcNoWG, InboundMatchRender, true, nowMs) {
		t.Fatalf("ib-vless should be excluded via excludeInboundIds")
	}

	// 4. manual mode.
	srcManual := protocol.ProfileSelfHostedSource{
		Enabled:    true,
		Mode:       protocol.SelfHostedModeManual,
		InboundIDs: []string{"ib-hy2"},
	}
	if !MatchInboundBySource(wkJP, ibHy2, srcManual, InboundMatchRender, true, nowMs) ||
		MatchInboundBySource(wkJP, ibVless, srcManual, InboundMatchRender, true, nowMs) {
		t.Fatalf("manual mode should match only listed inboundIds")
	}
}

func TestResolveProfileNodesForMemberHostOverrideModesAndPreview(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	now := time.Now()
	srv.mu.Lock()
	srv.state.Workers["wk-online"] = &protocol.WorkerInfo{
		ID: "wk-online", Name: "Tokyo-1", Region: "JP", Tags: []string{"JP", "VIP"},
		PublicHost: "jp1.example.com", LastSeen: now,
	}
	srv.hub.registerSession("wk-online", &workerSession{workerID: "wk-online", cancel: func() {}, pushCh: make(chan struct{}, 1)})
	srv.state.Workers["wk-offline"] = &protocol.WorkerInfo{
		ID: "wk-offline", Name: "US-Down", Region: "US", Tags: []string{"US"},
		PublicHost: "us1.example.com", LastSeen: now.Add(-10 * time.Minute),
	}
	srv.state.Inbounds["ib-jp"] = &protocol.InboundSpec{
		ID: "ib-jp", WorkerID: "wk-online", Core: "xray", Protocol: "vless", Tag: "vless-443",
		Remark: "JP Direct", Port: 443, Enabled: true, Tags: []string{"Main"},
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.state.Inbounds["ib-us"] = &protocol.InboundSpec{
		ID: "ib-us", WorkerID: "wk-offline", Core: "xray", Protocol: "vless", Tag: "vless-443",
		Remark: "US Offline", Port: 443, Enabled: true,
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.state.Hosts["h-cf"] = &protocol.HostOverrideSpec{
		ID: "h-cf", Remark: "CF Edge", Enabled: true, InboundIDs: []string{"ib-jp"},
		Address: "cf1.example.com\ncf2.example.com", Port: 2053,
	}
	srv.mu.Unlock()

	// Create a bound ordinary user for self-hosted rendering.
	u, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "viewer@example.com",
		Enable: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}

	// 1. Ordinary user resolution + HostOverrideMode="both" + SkipOfflineWorkers=true.
	resBoth, err := srv.ResolveProfileNodesForMember(context.Background(), protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeBoth,
	}, u.ID)
	if err != nil || !resBoth.MemberFound || resBoth.MemberInactive {
		t.Fatalf("user resolve failed: res=%+v err=%v", resBoth, err)
	}
	if resBoth.SkippedOffline != 1 || len(resBoth.Nodes) != 3 {
		t.Fatalf("expected 1 skipped offline + 3 nodes (1 direct + 2 host overrides), got skipped=%d nodes=%d", resBoth.SkippedOffline, len(resBoth.Nodes))
	}

	// 2. HostOverrideMode="override_only" omits direct origin link.
	resOverrideOnly, _ := srv.ResolveProfileNodesForMember(context.Background(), protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeOverrideOnly,
	}, u.ID)
	if len(resOverrideOnly.Nodes) != 2 {
		t.Fatalf("expected 2 override_only nodes, got %d", len(resOverrideOnly.Nodes))
	}
	for _, n := range resOverrideOnly.Nodes {
		if strings.Contains(n.URL, "jp1.example.com") {
			t.Fatalf("override_only should not emit direct origin host, got %s", n.URL)
		}
	}

	// 3. HostOverrideMode="direct_only" emits only direct node.
	resDirectOnly, _ := srv.ResolveProfileNodesForMember(context.Background(), protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeDirectOnly,
	}, u.ID)
	if len(resDirectOnly.Nodes) != 1 || !strings.Contains(resDirectOnly.Nodes[0].URL, "jp1.example.com") {
		t.Fatalf("expected 1 direct_only node, got %+v", resDirectOnly.Nodes)
	}

	// 4. PreviewSelfHostedSource reports both online and offline workers + variant counts.
	prev, err := srv.PreviewSelfHostedSource(protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeBoth,
	})
	if err != nil {
		t.Fatalf("PreviewSelfHostedSource: %v", err)
	}
	if prev.Summary.TotalWorkers != 2 || prev.Summary.OnlineWorkers != 1 || prev.Summary.OfflineWorkers != 1 ||
		prev.Summary.SkippedOfflineInbounds != 1 || prev.Summary.TotalVariants != 2 || prev.Summary.EstimatedNodeCount != 3 {
		t.Fatalf("unexpected preview summary: %+v", prev.Summary)
	}
	for _, ib := range prev.MatchedInbounds {
		if ib.ID == "ib-jp" && ib.EstimatedNodeCount != 3 {
			t.Fatalf("expected ib-jp estimatedNodeCount=3 in both mode, got %+v", ib)
		}
		if ib.ID == "ib-us" && ib.EstimatedNodeCount != 0 {
			t.Fatalf("expected offline skipped ib-us estimatedNodeCount=0, got %+v", ib)
		}
	}
	prevDirect, _ := srv.PreviewSelfHostedSource(protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeDirectOnly,
	})
	for _, ib := range prevDirect.MatchedInbounds {
		if ib.ID == "ib-jp" && ib.EstimatedNodeCount != 1 {
			t.Fatalf("expected ib-jp estimatedNodeCount=1 in direct_only mode, got %+v", ib)
		}
	}

	// 5. Anonymous bare-link resolution (memberID == "") skips auth-requiring inbounds and counts SkippedAuthRequired.
	srv.mu.Lock()
	srv.state.Inbounds["ib-wg"] = &protocol.InboundSpec{
		ID: "ib-wg", WorkerID: "wk-online", Core: "xray", Protocol: "wireguard", Tag: "wg-51820",
		Remark: "JP WG", Port: 51820, Enabled: true,
		WireguardSettings: &protocol.WireguardInboundSettings{
			SecretKey: "secWGKey",
			PublicKey: "pubKeyWG",
			Peers: []protocol.WireguardPeerSpec{
				{PublicKey: "peerPub", PrivateKey: "privKeyWG", AllowedIPs: []string{"10.0.0.2/32"}},
			},
		},
	}
	srv.mu.Unlock()
	resAnon, err := srv.ResolveProfileNodesForMember(context.Background(), protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeDirectOnly,
	}, "")
	if err != nil {
		t.Fatalf("anonymous resolve failed: %v", err)
	}
	if resAnon.SkippedAuthRequired != 1 || len(resAnon.Nodes) != 1 || !strings.HasPrefix(resAnon.Nodes[0].URL, "wireguard://") {
		t.Fatalf("expected anonymous resolution to skip auth inbound (SkippedAuthRequired=1) and emit clientless wg node, got skipped=%d nodes=%+v", resAnon.SkippedAuthRequired, resAnon.Nodes)
	}
}

func TestUserManagementAllowsFullLifecycleOnDemotedAndNormalUsers(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	// Seed an ordinary user + a demoted legacy user to verify full toggle/kick/delete lifecycle.
	u, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "member@example.com",
		Enable: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}
	srv.mu.Lock()
	srv.state.Users["usr_owner"] = &protocol.UserSpec{
		ID:           "usr_owner",
		Email:        "owner@local",
		UUID:         "11111111-1111-4111-8111-111111111111",
		Password:     "pass",
		TelemetryKey: "usr_owner",
		AuthMode:     protocol.UserAuthModeProfile,
		Enable:       true,
	}
	_ = srv.saveStateLocked()
	srv.mu.Unlock()

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)

	// 1. PUT enable:false -> 200 (no special owner lock)
	putBody, _ := json.Marshal(map[string]any{"email": "owner@local", "enable": false})
	putRec := httptest.NewRecorder()
	mux.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, "/api/v1/users/usr_owner", bytes.NewReader(putBody)))
	if putRec.Code != http.StatusOK {
		t.Fatalf("expected 200 updating demoted legacy user via PUT, got %d %s", putRec.Code, putRec.Body.String())
	}

	// 2. POST toggle enabled:true -> 200
	togBody, _ := json.Marshal(map[string]any{"enabled": true})
	togRec := httptest.NewRecorder()
	mux.ServeHTTP(togRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/usr_owner/toggle", bytes.NewReader(togBody)))
	if togRec.Code != http.StatusOK {
		t.Fatalf("expected 200 toggling demoted legacy user, got %d %s", togRec.Code, togRec.Body.String())
	}

	// 3. POST kick disable:true -> 200
	kickBody, _ := json.Marshal(map[string]any{"disable": true})
	kickRec := httptest.NewRecorder()
	mux.ServeHTTP(kickRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/usr_owner/kick", bytes.NewReader(kickBody)))
	if kickRec.Code != http.StatusOK {
		t.Fatalf("expected 200 kicking+disabling demoted legacy user, got %d %s", kickRec.Code, kickRec.Body.String())
	}

	// 4. POST batch disable -> 200
	batchBody, _ := json.Marshal(map[string]any{"action": "disable", "ids": []string{u.ID, "usr_owner"}})
	batchRec := httptest.NewRecorder()
	mux.ServeHTTP(batchRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/batch", bytes.NewReader(batchBody)))
	if batchRec.Code != http.StatusOK {
		t.Fatalf("expected 200 batch-disabling users, got %d %s", batchRec.Code, batchRec.Body.String())
	}

	gotOwner, ok := srv.GetUserSnapshot("usr_owner")
	if !ok || gotOwner.Enable {
		t.Fatalf("expected demoted legacy user to be disabled normally, got ok=%v user=%+v", ok, gotOwner)
	}
}

func TestSetMemberEnabledPreservesFields(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	expMs := time.Now().Add(72 * time.Hour).UnixMilli()
	created, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:        "preserve@example.com",
		Note:         "VIP-Note",
		Flow:         "xtls-rprx-vision",
		Enable:       boolPtr(true),
		ExpiryTime:   expMs,
		TotalGB:      50 << 30,
		ResetDay:     15,
		MaxOnlineIPs: 3,
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}

	updated, found, err := srv.SetMemberEnabled(context.Background(), created.ID, false)
	if err != nil || !found {
		t.Fatalf("SetMemberEnabled failed: found=%v err=%v", found, err)
	}
	if updated.Enable || updated.Note != "VIP-Note" || updated.Flow != "xtls-rprx-vision" ||
		updated.ExpiryTime != expMs || updated.TotalGB != (50<<30) || updated.ResetDay != 15 || updated.MaxOnlineIPs != 3 {
		t.Fatalf("SetMemberEnabled mutated unrelated fields: %+v", updated)
	}
}

func TestResolveProfileNodesForMemberConcurrentRace(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	now := time.Now()
	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID: "wk-1", Name: "Tokyo", Region: "JP", Tags: []string{"JP"}, PublicHost: "jp.example.com", LastSeen: now,
	}
	srv.hub.registerSession("wk-1", &workerSession{workerID: "wk-1", cancel: func() {}, pushCh: make(chan struct{}, 1)})
	srv.state.Inbounds["ib-1"] = &protocol.InboundSpec{
		ID: "ib-1", WorkerID: "wk-1", Core: "xray", Protocol: "vless", Tag: "vless-443", Remark: "JP VLESS", Port: 443, Enabled: true,
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.mu.Unlock()
	u, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "race@example.com",
		Enable: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}

	src := protocol.ProfileSelfHostedSource{Enabled: true, Mode: protocol.SelfHostedModeAll, SkipOfflineWorkers: true}
	var wg sync.WaitGroup
	// Concurrent readers simulating subscription bursts.
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				res, rErr := srv.ResolveProfileNodesForMember(context.Background(), src, u.ID)
				if rErr != nil || len(res.Nodes) != 1 {
					t.Errorf("concurrent resolve failed: err=%v nodes=%d", rErr, len(res.Nodes))
					return
				}
			}
		}()
	}
	// Concurrent writer simulating worker heartbeats mutating LastSeen/Metrics.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 60; j++ {
			srv.mu.Lock()
			srv.state.Workers["wk-1"].LastSeen = time.Now()
			srv.mu.Unlock()
		}
	}()
	wg.Wait()
}

func BenchmarkResolveProfileNodesForMemberConcurrent(b *testing.B) {
	srv, err := NewMasterServer("test-token", "", b.TempDir())
	if err != nil {
		b.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	now := time.Now()
	srv.mu.Lock()
	srv.state.Workers["wk-1"] = &protocol.WorkerInfo{
		ID: "wk-1", Name: "Tokyo", Region: "JP", Tags: []string{"JP"}, PublicHost: "jp.example.com", LastSeen: now,
	}
	srv.hub.registerSession("wk-1", &workerSession{workerID: "wk-1", cancel: func() {}, pushCh: make(chan struct{}, 1)})
	srv.state.Inbounds["ib-1"] = &protocol.InboundSpec{
		ID: "ib-1", WorkerID: "wk-1", Core: "xray", Protocol: "vless", Tag: "vless-443", Remark: "JP VLESS", Port: 443, Enabled: true,
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.mu.Unlock()
	u, _ := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "bench@example.com",
		Enable: boolPtr(true),
	})

	src := protocol.ProfileSelfHostedSource{Enabled: true, Mode: protocol.SelfHostedModeAll, SkipOfflineWorkers: true}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = srv.ResolveProfileNodesForMember(context.Background(), src, u.ID)
		}
	})
}
