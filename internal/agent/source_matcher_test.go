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
		ID: "wk-jp", Name: "Tokyo", Region: "JP", Group: "Asia",
		Tags: []string{"JP", "Home", "LowLatency"}, PublicHost: "jp.example.com",
	}
	wkUS := &protocol.WorkerInfo{
		ID: "wk-us", Name: "LA", Region: "US", Group: "America",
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
		WorkerGroups: []string{"asia"},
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
		ID: "wk-online", Name: "Tokyo-1", Region: "JP", Group: "Asia", Tags: []string{"JP", "VIP"},
		PublicHost: "jp1.example.com", LastSeen: now,
	}
	srv.hub.registerSession("wk-online", &workerSession{workerID: "wk-online", cancel: func() {}, pushCh: make(chan struct{}, 1)})
	srv.state.Workers["wk-offline"] = &protocol.WorkerInfo{
		ID: "wk-offline", Name: "US-Down", Region: "US", Group: "America", Tags: []string{"US"},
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

	// 1. Default owner auto-initialization + HostOverrideMode="both" + SkipOfflineWorkers=true.
	resBoth, err := srv.ResolveProfileNodesForMember(context.Background(), protocol.ProfileSelfHostedSource{
		Enabled:            true,
		Mode:               protocol.SelfHostedModeAll,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeBoth,
	}, protocol.OwnerUserID)
	if err != nil || !resBoth.MemberFound || resBoth.MemberInactive {
		t.Fatalf("owner resolve failed: res=%+v err=%v", resBoth, err)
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
	}, protocol.OwnerUserID)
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
	}, protocol.OwnerUserID)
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
}

func TestOwnerIdentityCannotBeDisabled(t *testing.T) {
	srv, err := NewMasterServer("test-token", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer: %v", err)
	}
	defer srv.Close()

	if _, _, err := srv.EnsureOwnerUser(context.Background()); err != nil {
		t.Fatalf("EnsureOwnerUser: %v", err)
	}

	mux := http.NewServeMux()
	srv.registerPanelHandlers(mux, nil)

	// 1. PUT enable:false -> 400
	putBody, _ := json.Marshal(map[string]any{"email": "owner@local", "enable": false})
	putRec := httptest.NewRecorder()
	mux.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, "/api/v1/users/"+protocol.OwnerUserID, bytes.NewReader(putBody)))
	if putRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 disabling usr_owner via PUT, got %d %s", putRec.Code, putRec.Body.String())
	}

	// 2. POST toggle enabled:false -> 403
	togBody, _ := json.Marshal(map[string]any{"enabled": false})
	togRec := httptest.NewRecorder()
	mux.ServeHTTP(togRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/"+protocol.OwnerUserID+"/toggle", bytes.NewReader(togBody)))
	if togRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 toggling usr_owner off, got %d %s", togRec.Code, togRec.Body.String())
	}

	// 3. POST kick disable:true -> 403
	kickBody, _ := json.Marshal(map[string]any{"disable": true})
	kickRec := httptest.NewRecorder()
	mux.ServeHTTP(kickRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/"+protocol.OwnerUserID+"/kick", bytes.NewReader(kickBody)))
	if kickRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 kicking+disabling usr_owner, got %d %s", kickRec.Code, kickRec.Body.String())
	}

	// 4. POST batch disable only usr_owner -> 403
	batchBody, _ := json.Marshal(map[string]any{"action": "disable", "ids": []string{protocol.OwnerUserID}})
	batchRec := httptest.NewRecorder()
	mux.ServeHTTP(batchRec, httptest.NewRequest(http.MethodPost, "/api/v1/users/batch", bytes.NewReader(batchBody)))
	if batchRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 batch-disabling usr_owner, got %d %s", batchRec.Code, batchRec.Body.String())
	}

	owner, ok := srv.GetUserSnapshot(protocol.OwnerUserID)
	if !ok || !owner.Enable || !owner.IsSystemOwner() {
		t.Fatalf("usr_owner must remain enabled and marked owner, got %+v", owner)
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
		ID: "wk-1", Name: "Tokyo", Region: "JP", Group: "Asia", Tags: []string{"JP"}, PublicHost: "jp.example.com", LastSeen: now,
	}
	srv.hub.registerSession("wk-1", &workerSession{workerID: "wk-1", cancel: func() {}, pushCh: make(chan struct{}, 1)})
	srv.state.Inbounds["ib-1"] = &protocol.InboundSpec{
		ID: "ib-1", WorkerID: "wk-1", Core: "xray", Protocol: "vless", Tag: "vless-443", Remark: "JP VLESS", Port: 443, Enabled: true,
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.mu.Unlock()
	if _, _, err := srv.EnsureOwnerUser(context.Background()); err != nil {
		t.Fatalf("EnsureOwnerUser: %v", err)
	}

	src := protocol.ProfileSelfHostedSource{Enabled: true, Mode: protocol.SelfHostedModeAll, SkipOfflineWorkers: true}
	var wg sync.WaitGroup
	// Concurrent readers simulating subscription bursts.
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				res, rErr := srv.ResolveProfileNodesForMember(context.Background(), src, protocol.OwnerUserID)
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
		ID: "wk-1", Name: "Tokyo", Region: "JP", Group: "Asia", Tags: []string{"JP"}, PublicHost: "jp.example.com", LastSeen: now,
	}
	srv.hub.registerSession("wk-1", &workerSession{workerID: "wk-1", cancel: func() {}, pushCh: make(chan struct{}, 1)})
	srv.state.Inbounds["ib-1"] = &protocol.InboundSpec{
		ID: "ib-1", WorkerID: "wk-1", Core: "xray", Protocol: "vless", Tag: "vless-443", Remark: "JP VLESS", Port: 443, Enabled: true,
		StreamSettings: protocol.StreamSettings{Network: "tcp", Security: "none"},
	}
	srv.mu.Unlock()
	_, _, _ = srv.EnsureOwnerUser(context.Background())

	src := protocol.ProfileSelfHostedSource{Enabled: true, Mode: protocol.SelfHostedModeAll, SkipOfflineWorkers: true}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = srv.ResolveProfileNodesForMember(context.Background(), src, protocol.OwnerUserID)
		}
	})
}
