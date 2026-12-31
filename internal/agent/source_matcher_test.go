package agent

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestMatchInboundByScopeMatrixAndAuthVsRender(t *testing.T) {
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

	// 1. Auth vs Render offline difference.
	scopeSkipOffline := protocol.InboundScope{
		Enabled:            true,
		Mode:               protocol.ScopeModeAll,
		SkipOfflineWorkers: true,
	}
	if !MatchInboundByScope(wkJP, ibVless, scopeSkipOffline, InboundMatchAuth, false, nowMs) {
		t.Fatalf("Auth mode MUST match offline worker even when SkipOfflineWorkers=true")
	}
	if MatchInboundByScope(wkJP, ibVless, scopeSkipOffline, InboundMatchRender, false, nowMs) {
		t.Fatalf("Render mode MUST skip offline worker when SkipOfflineWorkers=true")
	}
	if !MatchInboundByScope(wkJP, ibVless, scopeSkipOffline, InboundMatchRender, true, nowMs) {
		t.Fatalf("Render mode MUST match online worker")
	}
	if MatchInboundByScope(wkJP, ibRelay, scopeSkipOffline, InboundMatchAuth, true, nowMs) {
		t.Fatalf("Internal relay inbound must never match")
	}

	// 2. Empty selector safety guard: must NOT accidentally match everything.
	emptySelector := protocol.InboundScope{
		Enabled: true,
		Mode:    protocol.ScopeModeSelector,
	}
	if MatchInboundByScope(wkJP, ibVless, emptySelector, InboundMatchAuth, true, nowMs) {
		t.Fatalf("empty selector must NOT match anything without dimensions or explicit inboundIds")
	}

	// 3. tagMatchMode: "any" vs "all" on workerTags & inboundTags.
	scopeTagsAny := protocol.InboundScope{
		Enabled:      true,
		Mode:         protocol.ScopeModeSelector,
		WorkerTags:   []string{"jp", "NonExistent"},
		TagMatchMode: protocol.TagMatchModeAny,
	}
	if !MatchInboundByScope(wkJP, ibVless, scopeTagsAny, InboundMatchRender, true, nowMs) {
		t.Fatalf("tagMatchMode=any should match when at least one tag hits")
	}
	scopeTagsAllMiss := scopeTagsAny
	scopeTagsAllMiss.TagMatchMode = protocol.TagMatchModeAll
	if MatchInboundByScope(wkJP, ibVless, scopeTagsAllMiss, InboundMatchRender, true, nowMs) {
		t.Fatalf("tagMatchMode=all should NOT match when one required workerTag is missing")
	}
	scopeTagsAllHit := protocol.InboundScope{
		Enabled:      true,
		Mode:         protocol.ScopeModeSelector,
		WorkerTags:   []string{"jp", "home"},
		InboundTags:  []string{"primary", "tls"},
		TagMatchMode: protocol.TagMatchModeAll,
		Protocols:    []string{"vless"},
		Cores:        []string{"xray"},
		Regions:      []string{"jp"},
	}
	if !MatchInboundByScope(wkJP, ibVless, scopeTagsAllHit, InboundMatchRender, true, nowMs) {
		t.Fatalf("tagMatchMode=all + multi-dimension AND should match ibVless")
	}
	if MatchInboundByScope(wkJP, ibHy2, scopeTagsAllHit, InboundMatchRender, true, nowMs) {
		t.Fatalf("ibHy2 should not match vless/xray/primary+tls selector")
	}

	// 4. excludeInboundIds & includeClientless=false.
	falseVal := false
	scopeNoWG := protocol.InboundScope{
		Enabled:           true,
		Mode:              protocol.ScopeModeAll,
		IncludeClientless: &falseVal,
		ExcludeInboundIDs: []string{"ib-vless"},
	}
	if MatchInboundByScope(wkUS, ibWG, scopeNoWG, InboundMatchRender, true, nowMs) {
		t.Fatalf("WireGuard should be excluded when includeClientless=false")
	}
	if MatchInboundByScope(wkJP, ibVless, scopeNoWG, InboundMatchRender, true, nowMs) {
		t.Fatalf("ib-vless should be excluded via excludeInboundIds")
	}

	// 5. manual mode.
	scopeManual := protocol.InboundScope{
		Enabled:    true,
		Mode:       protocol.ScopeModeManual,
		InboundIDs: []string{"ib-hy2"},
	}
	if !MatchInboundByScope(wkJP, ibHy2, scopeManual, InboundMatchRender, true, nowMs) ||
		MatchInboundByScope(wkJP, ibVless, scopeManual, InboundMatchRender, true, nowMs) {
		t.Fatalf("manual mode should match only listed inboundIds")
	}
}

func TestResolveAgentUserNodesHostOverrideModesAndPreview(t *testing.T) {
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

	// Create user with HostOverrideMode="both" + SkipOfflineWorkers=true.
	u, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "viewer@example.com",
		Tags:   []string{"SelfHosted"},
		Enable: boolPtr(true),
		Scope: &protocol.InboundScope{
			Enabled:            true,
			Mode:               protocol.ScopeModeAll,
			SkipOfflineWorkers: true,
			HostOverrideMode:   protocol.HostOverrideModeBoth,
		},
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}

	// 1. Both mode emits 1 direct + 2 host override nodes, skipping offline wk-offline.
	resBoth, err := srv.ResolveAgentUserNodes(context.Background(), u.ID)
	if err != nil || !resBoth.UserFound || !resBoth.Active {
		t.Fatalf("user resolve failed: res=%+v err=%v", resBoth, err)
	}
	if resBoth.SkippedOffline != 1 || len(resBoth.Nodes) != 3 {
		t.Fatalf("expected 1 skipped offline + 3 nodes (1 direct + 2 host overrides), got skipped=%d nodes=%d", resBoth.SkippedOffline, len(resBoth.Nodes))
	}

	// 2. HostOverrideMode="override_only" omits direct origin link.
	testBindUsersToScope(t, srv, protocol.InboundScope{
		Enabled:            true,
		Mode:               protocol.ScopeModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeOverrideOnly,
	}, u.ID)
	resOverrideOnly, _ := srv.ResolveAgentUserNodes(context.Background(), u.ID)
	if len(resOverrideOnly.Nodes) != 2 {
		t.Fatalf("expected 2 override_only nodes, got %d", len(resOverrideOnly.Nodes))
	}
	for _, n := range resOverrideOnly.Nodes {
		if strings.Contains(n.URL, "jp1.example.com") {
			t.Fatalf("override_only should not emit direct origin host, got %s", n.URL)
		}
	}

	// 3. HostOverrideMode="direct_only" emits only direct node.
	testBindUsersToScope(t, srv, protocol.InboundScope{
		Enabled:            true,
		Mode:               protocol.ScopeModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeDirectOnly,
	}, u.ID)
	resDirectOnly, _ := srv.ResolveAgentUserNodes(context.Background(), u.ID)
	if len(resDirectOnly.Nodes) != 1 || !strings.Contains(resDirectOnly.Nodes[0].URL, "jp1.example.com") {
		t.Fatalf("expected 1 direct_only node, got %+v", resDirectOnly.Nodes)
	}

	// 4. PreviewInboundScope reports both online and offline workers + variant counts.
	prev, err := srv.PreviewInboundScope(protocol.InboundScope{
		Enabled:            true,
		Mode:               protocol.ScopeModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeBoth,
	})
	if err != nil {
		t.Fatalf("PreviewInboundScope: %v", err)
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
	prevDirect, _ := srv.PreviewInboundScope(protocol.InboundScope{
		Enabled:            true,
		Mode:               protocol.ScopeModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeDirectOnly,
	})
	for _, ib := range prevDirect.MatchedInbounds {
		if ib.ID == "ib-jp" && ib.EstimatedNodeCount != 1 {
			t.Fatalf("expected ib-jp estimatedNodeCount=1 in direct_only mode, got %+v", ib)
		}
	}
}

func TestUserManagementAllowsFullLifecycleOnNormalUsers(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	u, err := srv.CreateMemberUser(context.Background(), protocol.UpsertUserRequest{
		Email:  "member@example.com",
		Enable: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}
	srv.mu.Lock()
	srv.state.Users["usr-life-1"] = &protocol.UserSpec{
		ID:           "usr-life-1",
		Email:        "life1@local",
		UUID:         "11111111-1111-4111-8111-111111111111",
		Password:     "pass",
		TelemetryKey: "usr-life-1",
		Enable:       true,
	}
	_ = srv.saveStateLocked()
	srv.mu.Unlock()

	enFalse := false
	if _, found, err := srv.UpdateMemberUser(context.Background(), "usr-life-1", protocol.UpsertUserRequest{Email: "life1@local", Enable: &enFalse}); err != nil || !found {
		t.Fatalf("expected UpdateMemberUser to succeed, found=%v err=%v", found, err)
	}
	if _, found, err := srv.SetMemberEnabled(context.Background(), "usr-life-1", true); err != nil || !found {
		t.Fatalf("expected SetMemberEnabled(true) to succeed, found=%v err=%v", found, err)
	}
	if _, found, err := srv.SetMemberEnabled(context.Background(), "usr-life-1", false); err != nil || !found {
		t.Fatalf("expected SetMemberEnabled(false) to succeed, found=%v err=%v", found, err)
	}
	if _, found, err := srv.SetMemberEnabled(context.Background(), u.ID, false); err != nil || !found {
		t.Fatalf("expected SetMemberEnabled(u.ID, false) to succeed, found=%v err=%v", found, err)
	}

	gotUser, ok := srv.GetUserSnapshot("usr-life-1")
	if !ok || gotUser.Enable {
		t.Fatalf("expected user to be disabled normally, got ok=%v user=%+v", ok, gotUser)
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
		Tags:         []string{"VIP"},
		Flow:         "xtls-rprx-vision",
		Enable:       boolPtr(true),
		ExpiryTime:   expMs,
		TotalGB:      50 << 30,
		ResetDay:     15,
		MaxOnlineIPs: 3,
		Scope: &protocol.InboundScope{
			Enabled: true,
			Mode:    protocol.ScopeModeAll,
		},
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}

	updated, found, err := srv.SetMemberEnabled(context.Background(), created.ID, false)
	if err != nil || !found {
		t.Fatalf("SetMemberEnabled failed: found=%v err=%v", found, err)
	}
	if updated.Enable || updated.Note != "VIP-Note" || updated.Flow != "xtls-rprx-vision" ||
		updated.ExpiryTime != expMs || updated.TotalGB != (50<<30) || updated.ResetDay != 15 ||
		updated.MaxOnlineIPs != 3 || !updated.Scope.Enabled || updated.Scope.Mode != protocol.ScopeModeAll {
		t.Fatalf("SetMemberEnabled mutated unrelated fields: %+v", updated)
	}
}

func TestResolveAgentUserNodesConcurrentRace(t *testing.T) {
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
		Scope: &protocol.InboundScope{
			Enabled:            true,
			Mode:               protocol.ScopeModeAll,
			SkipOfflineWorkers: true,
		},
	})
	if err != nil {
		t.Fatalf("CreateMemberUser: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				res, rErr := srv.ResolveAgentUserNodes(context.Background(), u.ID)
				if rErr != nil || len(res.Nodes) != 1 {
					t.Errorf("concurrent resolve failed: err=%v nodes=%d", rErr, len(res.Nodes))
					return
				}
			}
		}()
	}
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

func BenchmarkResolveAgentUserNodesConcurrent(b *testing.B) {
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
		Scope: &protocol.InboundScope{
			Enabled:            true,
			Mode:               protocol.ScopeModeAll,
			SkipOfflineWorkers: true,
		},
	})

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = srv.ResolveAgentUserNodes(context.Background(), u.ID)
		}
	})
}
