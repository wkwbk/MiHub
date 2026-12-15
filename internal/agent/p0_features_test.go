package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
)

func TestHostOverridesMultiAddressAndUserHydration(t *testing.T) {
	srv, err := NewMasterServer("tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer failed: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	// Register worker & create WS+TLS inbound
	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "us-01",
		Name:       "US-Edge",
		PublicHost: "origin.example.com",
	})

	ibBody, _ := json.Marshal(protocol.UpsertInboundRequest{
		WorkerID: "us-01",
		Remark:   "US-WS",
		Protocol: "vless",
		Port:     443,
		StreamSettings: &protocol.StreamSettings{
			Network:  "ws",
			Security: "tls",
			WSSettings: &protocol.WSSettings{
				Path: "/ws",
				Host: "origin.example.com",
			},
			TLSSettings: &protocol.TLSSettings{
				ServerName: "origin.example.com",
			},
		},
	})
	ibRec := httptest.NewRecorder()
	srv.handleInbounds(ibRec, httptest.NewRequest(http.MethodPost, "/api/v1/inbounds", bytes.NewReader(ibBody)))
	if ibRec.Code != http.StatusCreated {
		t.Fatalf("create inbound failed: %s", ibRec.Body.String())
	}
	var ibResp struct {
		Inbound protocol.InboundSpec `json:"inbound"`
	}
	_ = json.Unmarshal(ibRec.Body.Bytes(), &ibResp)

	usrBody, _ := json.Marshal(protocol.UpsertUserRequest{
		Email: "alice",
	})
	usrRec := httptest.NewRecorder()
	srv.handleUsers(usrRec, httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewReader(usrBody)))
	if usrRec.Code != http.StatusCreated {
		t.Fatalf("create user failed: %s", usrRec.Body.String())
	}
	var usrResp struct {
		User protocol.UserSpec `json:"user"`
	}
	_ = json.Unmarshal(usrRec.Body.Bytes(), &usrResp)
	testBindUsersToAllInbounds(t, srv, usrResp.User.ID)

	// Create Host override with 2 CF preferred IPs + SNI/Fingerprint overrides
	hostBody, _ := json.Marshal(protocol.UpsertHostOverrideRequest{
		Remark:      "CF优选",
		InboundIDs:  []string{ibResp.Inbound.ID},
		Address:     "104.16.1.1\n104.16.1.2",
		Port:        2053,
		Security:    "tls",
		SNI:         "cdn.example.com",
		Host:        "cdn.example.com",
		Path:        "/cf-ws",
		Fingerprint: "chrome",
		Tags:        []string{"CF", "优选"},
	})
	hostRec := httptest.NewRecorder()
	srv.handleHosts(hostRec, httptest.NewRequest(http.MethodPost, "/api/v1/hosts", bytes.NewReader(hostBody)))
	if hostRec.Code != http.StatusCreated {
		t.Fatalf("create host failed (%d): %s", hostRec.Code, hostRec.Body.String())
	}
	var hostResp struct {
		Success          bool                      `json:"success"`
		Host             protocol.HostOverrideSpec `json:"host"`
		AffectedInbounds []protocol.InboundSpec    `json:"affectedInbounds"`
	}
	_ = json.Unmarshal(hostRec.Body.Bytes(), &hostResp)
	if len(hostResp.AffectedInbounds) != 1 || len(hostResp.AffectedInbounds[0].Clients) != 1 {
		t.Fatalf("expected 1 affected inbound with 1 client, got %+v", hostResp.AffectedInbounds)
	}
	hostLinks := hostResp.AffectedInbounds[0].Clients[0].HostLinks
	if len(hostLinks) != 2 {
		t.Fatalf("expected 2 expanded host links, got %d", len(hostLinks))
	}
	if !strings.Contains(hostLinks[0].ShareLink, "104.16.1.1:2053") ||
		!strings.Contains(hostLinks[0].ShareLink, "sni=cdn.example.com") ||
		!strings.Contains(hostLinks[0].ShareLink, "fp=chrome") {
		t.Fatalf("unexpected overridden share link: %s", hostLinks[0].ShareLink)
	}
	if !strings.Contains(hostLinks[1].ShareLink, "104.16.1.2:2053") {
		t.Fatalf("unexpected second host link: %s", hostLinks[1].ShareLink)
	}

	// Verify user hydration includes base + 2 host links
	uListRec := httptest.NewRecorder()
	srv.handleUsers(uListRec, httptest.NewRequest(http.MethodGet, "/api/v1/users", nil))
	var uList struct {
		Users []protocol.UserSpec `json:"users"`
	}
	_ = json.Unmarshal(uListRec.Body.Bytes(), &uList)
	if len(uList.Users) != 1 || len(uList.Users[0].Links) != 3 {
		t.Fatalf("expected 3 user links (1 base + 2 hosts), got %+v", uList.Users)
	}

	// Toggle host off -> hostLinks cleared
	toggleRec := httptest.NewRecorder()
	srv.handleHostSubroutes(toggleRec, httptest.NewRequest(http.MethodPost, "/api/v1/hosts/"+hostResp.Host.ID+"/toggle", strings.NewReader(`{"enabled":false}`)))
	if toggleRec.Code != http.StatusOK {
		t.Fatalf("toggle host failed: %s", toggleRec.Body.String())
	}
	var toggleResp struct {
		AffectedInbounds []protocol.InboundSpec `json:"affectedInbounds"`
	}
	_ = json.Unmarshal(toggleRec.Body.Bytes(), &toggleResp)
	if len(toggleResp.AffectedInbounds[0].Clients[0].HostLinks) != 0 {
		t.Fatalf("expected 0 hostLinks after disable")
	}

	// Delete inbound prunes inboundId from host
	delRec := httptest.NewRecorder()
	srv.handleInboundSubroutes(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/inbounds/"+ibResp.Inbound.ID, nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete inbound failed: %s", delRec.Body.String())
	}
	srv.mu.RLock()
	remainingHost := srv.state.Hosts[hostResp.Host.ID]
	srv.mu.RUnlock()
	if len(remainingHost.InboundIDs) != 0 {
		t.Fatalf("expected inboundId pruned from host after deletion, got %+v", remainingHost.InboundIDs)
	}
}

func TestBalancersObservatoryRouteTesterAndStateExportImport(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewMasterServer("tok", "", dir)
	if err != nil {
		t.Fatalf("NewMasterServer failed: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	testRegisterWorker(t, srv, protocol.WorkerRegisterRequest{
		ID:         "jp-01",
		Name:       "JP-1",
		PublicHost: "jp.example.com",
	})

	// Add global outbound matching selector prefix "hk-"
	gobBody, _ := json.Marshal(protocol.UpsertGlobalOutboundRequest{
		Tag:             "hk-node-1",
		Protocol:        "socks",
		ApplyAllWorkers: true,
		Settings: map[string]any{
			"servers": []map[string]any{{"address": "1.2.3.4", "port": 1080}},
		},
	})
	gobRec := httptest.NewRecorder()
	srv.handleGlobalOutbounds(gobRec, httptest.NewRequest(http.MethodPost, "/api/v1/outbounds", bytes.NewReader(gobBody)))
	if gobRec.Code != http.StatusCreated {
		t.Fatalf("create global outbound failed: %s", gobRec.Body.String())
	}

	// Create Balancer
	balBody, _ := json.Marshal(protocol.UpsertBalancerRequest{
		Tag:             "hk-pool",
		Remark:          "香港负载池",
		Selector:        []string{"hk-"},
		Strategy:        "leastPing",
		FallbackTag:     "direct",
		ApplyAllWorkers: true,
	})
	balRec := httptest.NewRecorder()
	srv.handleBalancers(balRec, httptest.NewRequest(http.MethodPost, "/api/v1/balancers", bytes.NewReader(balBody)))
	if balRec.Code != http.StatusCreated {
		t.Fatalf("create balancer failed: %s", balRec.Body.String())
	}

	// Configure Observatory
	obsBody, _ := json.Marshal(protocol.ObservatoryConfig{
		Enabled:           true,
		ProbeURL:          "https://cp.cloudflare.com/generate_204",
		ProbeInterval:     "30s",
		EnableConcurrency: true,
	})
	obsRec := httptest.NewRecorder()
	srv.handleObservatory(obsRec, httptest.NewRequest(http.MethodPost, "/api/v1/observatory", bytes.NewReader(obsBody)))
	if obsRec.Code != http.StatusOK {
		t.Fatalf("update observatory failed: %s", obsRec.Body.String())
	}

	// Add Routing Profile targeting balancerTag
	rpBody, _ := json.Marshal(protocol.UpsertRoutingProfileRequest{
		Name:            "Balancer Profile",
		ApplyAllWorkers: true,
		Priority:        10,
		Rules: []protocol.RoutingRuleSpec{
			{
				Remark:      "OpenAI -> hk-pool",
				Enabled:     true,
				Type:        "field",
				Domain:      []string{"geosite:openai"},
				Port:        "443",
				Network:     "tcp",
				BalancerTag: "hk-pool",
			},
		},
	})
	rpRec := httptest.NewRecorder()
	srv.handleRoutingProfiles(rpRec, httptest.NewRequest(http.MethodPost, "/api/v1/routing-profiles", bytes.NewReader(rpBody)))
	if rpRec.Code != http.StatusCreated {
		t.Fatalf("create routing profile failed: %s", rpRec.Body.String())
	}

	// Verify config preview includes balancer + observatory
	prevRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(prevRec, httptest.NewRequest(http.MethodGet, "/api/v1/workers/jp-01/config-preview", nil))
	if prevRec.Code != http.StatusOK {
		t.Fatalf("config preview failed: %s", prevRec.Body.String())
	}
	var prevResp struct {
		XrayConfig string `json:"xrayConfig"`
	}
	_ = json.Unmarshal(prevRec.Body.Bytes(), &prevResp)
	if !strings.Contains(prevResp.XrayConfig, `"balancerTag": "hk-pool"`) || !strings.Contains(prevResp.XrayConfig, `"observatory"`) {
		t.Fatalf("expected balancerTag and observatory in xrayConfig:\n%s", prevResp.XrayConfig)
	}

	// Verify route tester
	rtBody, _ := json.Marshal(protocol.RouteTestRequest{
		WorkerID: "jp-01",
		Domain:   "api.openai.com",
		Port:     443,
		Network:  "tcp",
	})
	rtRec := httptest.NewRecorder()
	srv.handleRoutingTest(rtRec, httptest.NewRequest(http.MethodPost, "/api/v1/routing/test", bytes.NewReader(rtBody)))
	if rtRec.Code != http.StatusOK {
		t.Fatalf("routing test failed: %s", rtRec.Body.String())
	}
	var rtResp struct {
		Success bool                       `json:"success"`
		Result  protocol.RouteTestResponse `json:"result"`
	}
	_ = json.Unmarshal(rtRec.Body.Bytes(), &rtResp)
	if !rtResp.Result.Matched || rtResp.Result.ActionType != "balancer" || rtResp.Result.FinalBalancerTag != "hk-pool" || len(rtResp.Result.BalancerCandidates) != 1 || rtResp.Result.Core != "xray" {
		t.Fatalf("unexpected route test result: %+v", rtResp.Result)
	}

	// Verify kernel-aware sing-box routing test
	rtSBBody, _ := json.Marshal(protocol.RouteTestRequest{
		WorkerID: "jp-01",
		Core:     "sing-box",
		Domain:   "api.openai.com",
		Port:     443,
		Network:  "tcp",
	})
	rtSBRec := httptest.NewRecorder()
	srv.handleRoutingTest(rtSBRec, httptest.NewRequest(http.MethodPost, "/api/v1/routing/test", bytes.NewReader(rtSBBody)))
	if rtSBRec.Code != http.StatusOK {
		t.Fatalf("sing-box routing test failed: %s", rtSBRec.Body.String())
	}
	var rtSBResp struct {
		Success bool                       `json:"success"`
		Result  protocol.RouteTestResponse `json:"result"`
	}
	_ = json.Unmarshal(rtSBRec.Body.Bytes(), &rtSBResp)
	if rtSBResp.Result.Core != "sing-box" || !rtSBResp.Result.Matched || rtSBResp.Result.FinalBalancerTag != "hk-pool" {
		t.Fatalf("unexpected sing-box route test result: %+v", rtSBResp.Result)
	}

	// Verify outbound test endpoint (blackhole/direct)
	testObRec := httptest.NewRecorder()
	srv.handleWorkerSubroutes(testObRec, httptest.NewRequest(http.MethodPost, "/api/v1/workers/jp-01/outbounds/test", strings.NewReader(`{"tags":["blocked"]}`)))
	if testObRec.Code != http.StatusOK {
		t.Fatalf("outbound test failed: %s", testObRec.Body.String())
	}

	// Verify state export -> import round-trips hosts, balancers, observatory
	expRec := httptest.NewRecorder()
	srv.handleStateExport(expRec, httptest.NewRequest(http.MethodGet, "/api/v1/state/export", nil))
	if expRec.Code != http.StatusOK {
		t.Fatalf("state export failed: %s", expRec.Body.String())
	}

	srv2, err := NewMasterServer("tok", "", t.TempDir())
	if err != nil {
		t.Fatalf("NewMasterServer 2 failed: %v", err)
	}
	t.Cleanup(func() { _ = srv2.Close() })
	impRec := httptest.NewRecorder()
	srv2.handleStateImport(impRec, httptest.NewRequest(http.MethodPost, "/api/v1/state/import", bytes.NewReader(expRec.Body.Bytes())))
	if impRec.Code != http.StatusOK {
		t.Fatalf("state import failed: %s", impRec.Body.String())
	}
	srv2.mu.RLock()
	balCount := len(srv2.state.Balancers)
	obsPtr := srv2.state.Observatory
	srv2.mu.RUnlock()
	if balCount != 1 || obsPtr == nil || !obsPtr.Enabled {
		t.Fatalf("expected balancers & observatory restored, got balCount=%d obs=%+v", balCount, obsPtr)
	}
}
