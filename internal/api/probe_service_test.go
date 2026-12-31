package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestProbeServiceDoHFallbackAndCooldown(t *testing.T) {
	var primaryCalls atomic.Int32
	var secondaryCalls atomic.Int32

	primarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		primaryCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer primarySrv.Close()

	secondarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondaryCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Answer": []map[string]any{{"type": 1, "data": "18.162.97.202"}},
		})
	}))
	defer secondarySrv.Close()

	svc := newProbeService(nil, netutil.OutboundPolicy{AllowPrivate: true})
	svc.dohEndpoints = []string{primarySrv.URL, secondarySrv.URL}
	svc.systemLookupIP = nil

	ip1 := svc.resolveDomainDoH(context.Background(), "node-a.example.com", true)
	if ip1 != "18.162.97.202" {
		t.Fatalf("expected fallback IP 18.162.97.202, got %q", ip1)
	}
	if primaryCalls.Load() != 1 || secondaryCalls.Load() != 1 {
		t.Fatalf("expected primary=1 secondary=1 calls, got primary=%d secondary=%d", primaryCalls.Load(), secondaryCalls.Load())
	}

	// Subsequent query should skip cooled-down primary and hit secondary directly.
	ip2 := svc.resolveDomainDoH(context.Background(), "node-b.example.com", true)
	if ip2 != "18.162.97.202" {
		t.Fatalf("expected secondary IP 18.162.97.202, got %q", ip2)
	}
	if primaryCalls.Load() != 1 {
		t.Fatalf("expected cooled-down primary to be skipped (calls=1), got %d", primaryCalls.Load())
	}
	if secondaryCalls.Load() != 2 {
		t.Fatalf("expected secondary calls=2, got %d", secondaryCalls.Load())
	}
}

func TestProbeServiceDoHAAAAFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		qType := r.URL.Query().Get("type")
		if qType == "A" {
			_ = json.NewEncoder(w).Encode(map[string]any{"Answer": []map[string]any{}})
			return
		}
		if qType == "AAAA" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Answer": []map[string]any{{"type": 28, "data": "2606:4700:4700::1111"}},
			})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()

	svc := newProbeService(nil, netutil.OutboundPolicy{AllowPrivate: true})
	svc.dohEndpoints = []string{srv.URL}
	svc.systemLookupIP = nil

	ip := svc.resolveDomainDoH(context.Background(), "v6only.example.com", true)
	if ip != "2606:4700:4700::1111" {
		t.Fatalf("expected AAAA IP 2606:4700:4700::1111, got %q", ip)
	}
}

func TestProbeServiceSystemDNSFallbackFiltersFakeAndPrivateIPs(t *testing.T) {
	failingTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusBadGateway,
			Body:       io.NopCloser(strings.NewReader("bad gateway")),
			Request:    r,
		}, nil
	})

	svc := newProbeService(nil, netutil.OutboundPolicy{
		AllowPrivate: false,
		Transport:    failingTransport,
	})
	svc.dohEndpoints = []string{
		"https://doh-one.example/dns-query",
		"https://doh-two.example/dns-query",
	}
	svc.systemLookupIP = func(_ context.Context, _, _ string) ([]net.IP, error) {
		return []net.IP{
			net.ParseIP("198.18.0.1"),
			net.ParseIP("127.0.0.1"),
			net.ParseIP("2406:da1e:acc:2800:79dc:9b80:83d1:24ee"),
			net.ParseIP("18.162.97.202"),
		}, nil
	}

	ip := svc.resolveDomainDoH(context.Background(), "fallback.example.com", true)
	if ip != "18.162.97.202" {
		t.Fatalf("expected public IPv4 18.162.97.202 after filtering Fake-IP/private IPs, got %q", ip)
	}

	// If system DNS returns only private/Fake-IPs or errors, resolveDomainDoH returns empty string.
	svc.systemLookupIP = func(_ context.Context, _, _ string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("198.18.0.2")}, nil
	}
	if got := svc.resolveDomainDoH(context.Background(), "fakeip-only.example.com", true); got != "" {
		t.Fatalf("expected empty IP when only Fake-IP is returned, got %q", got)
	}

	svc.systemLookupIP = func(_ context.Context, _, _ string) ([]net.IP, error) {
		return nil, errors.New("dns failure")
	}
	if got := svc.resolveDomainDoH(context.Background(), "err.example.com", true); got != "" {
		t.Fatalf("expected empty IP on system DNS error, got %q", got)
	}
}

func newTestProbeRouter(t *testing.T, dohURL, ipAPIURL string) (*Router, *repo.DataRepo) {
	t.Helper()
	database, err := db.Open(context.Background(), filepath.Join(t.TempDir(), db.DefaultFilename))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	dataRepo := repo.NewDataRepo(database)
	cacheRepo := repo.NewCacheRepo(database)
	settingsRepo := repo.NewSettingsRepo(database)
	probeSvc := newProbeService(cacheRepo, netutil.OutboundPolicy{AllowPrivate: true})
	probeSvc.ConfigureTestNetwork(NetworkTestConfig{
		Outbound:           netutil.OutboundPolicy{AllowPrivate: true},
		AllowPrivateTcping: true,
		DoHEndpoint:        dohURL,
		IPAPIEndpoint:      ipAPIURL,
	})
	return &Router{
		data:     dataRepo,
		cache:    cacheRepo,
		settings: settingsRepo,
		probe:    probeSvc,
	}, dataRepo
}

func TestHandleAgentProbeControlPlaneConcurrentEntryRefreshAndLatencyBackfill(t *testing.T) {
	var dohCalls atomic.Int32
	dohSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dohCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Answer": []map[string]any{{"type": 1, "data": "223.5.5.5"}},
		})
	}))
	defer dohSrv.Close()

	ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"status": "success", "query": "223.5.5.5", "countryCode": "CN", "country": "China", "as": "AS37963 Alibaba", "org": "Alibaba", "isp": "Alibaba"},
		})
	}))
	defer ipAPISrv.Close()

	rt, dataRepo := newTestProbeRouter(t, dohSrv.URL, ipAPISrv.URL)

	// 1. refreshEntry=true concurrently refreshes stale entry IP (1.1.1.1 -> 223.5.5.5) and merges with fresh exit IP (149.18.1.2).
	if err := dataRepo.PutManualNode(context.Background(), map[string]any{
		"id":      "n-refresh",
		"name":    "RelayNode",
		"url":     "vless://11111111-1111-1111-1111-111111111111@relay.example.com:443?type=tcp#Relay",
		"enabled": true,
		"network": map[string]any{
			"ip":          "1.1.1.1",
			"countryCode": "US",
			"networkType": "direct",
		},
	}); err != nil {
		t.Fatalf("PutManualNode n-refresh: %v", err)
	}

	rt.agentProbeTestHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("inner agent handler failed to decode cloned body: %v", err)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"probeCore": "sing-box",
			"results": []map[string]any{
				{
					"id":         "n-refresh",
					"ok":         true,
					"latencyMs":  88,
					"probeMode":  "core",
					"coreEngine": "sing-box",
					"exitIp":     "149.18.1.2",
					"country":    "SG",
					"asn":        "AS45102",
					"org":        "Alibaba SG",
				},
			},
		})
	})

	reqBody := bytes.NewBufferString(`{"targets":[{"id":"n-refresh","url":"vless://11111111-1111-1111-1111-111111111111@relay.example.com:443?type=tcp#Relay"}],"mode":"geo","refreshEntry":true}`)
	req := httptest.NewRequest(http.MethodPost, "/api/agent/probe", reqBody)
	cloned := req.Clone(req.Context())
	cloned.URL.Path = "/api/v1/probe"
	rec := httptest.NewRecorder()
	rt.handleAgentProbeControlPlane(rec, req, cloned)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from handleAgentProbeControlPlane, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	networks, _ := resp["networks"].(map[string]any)
	netObj, _ := networks["n-refresh"].(map[string]any)
	if netObj["ip"] != "223.5.5.5" || netObj["exitIp"] != "149.18.1.2" || netObj["isRelay"] != true || netObj["networkType"] != "relay" {
		t.Fatalf("expected refreshed entry IP + fresh exit IP merged as relay, got %+v", netObj)
	}

	stored, err := dataRepo.GetNodesByIDs(context.Background(), []string{"n-refresh"})
	if err != nil {
		t.Fatalf("GetNodesByIDs: %v", err)
	}
	storedNet, _ := stored["n-refresh"]["network"].(map[string]any)
	if storedNet["ip"] != "223.5.5.5" || storedNet["exitIp"] != "149.18.1.2" {
		t.Fatalf("expected persisted network updated atomically, got %+v", storedNet)
	}

	// 2. mode="latency" without exitIp still backfills missing entry IP into networks & persists it.
	if err := dataRepo.PutManualNode(context.Background(), map[string]any{
		"id":      "n-latency",
		"name":    "LatencyOnly",
		"url":     "vless://11111111-1111-1111-1111-111111111111@lat.example.com:443?type=tcp#Lat",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutManualNode n-latency: %v", err)
	}
	rt.agentProbeTestHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"probeCore": "sing-box",
			"results": []map[string]any{
				{
					"id":         "n-latency",
					"ok":         true,
					"latencyMs":  42,
					"probeMode":  "core",
					"coreEngine": "sing-box",
				},
			},
		})
	})

	reqLat := httptest.NewRequest(http.MethodPost, "/api/agent/probe", bytes.NewBufferString(`{"targets":[{"id":"n-latency","url":"vless://11111111-1111-1111-1111-111111111111@lat.example.com:443?type=tcp#Lat"}],"mode":"latency"}`))
	clonedLat := reqLat.Clone(reqLat.Context())
	clonedLat.URL.Path = "/api/v1/probe"
	recLat := httptest.NewRecorder()
	rt.handleAgentProbeControlPlane(recLat, reqLat, clonedLat)
	if recLat.Code != http.StatusOK {
		t.Fatalf("expected 200 from latency backfill, got %d: %s", recLat.Code, recLat.Body.String())
	}

	var respLat map[string]any
	if err := json.Unmarshal(recLat.Body.Bytes(), &respLat); err != nil {
		t.Fatalf("decode latency response: %v", err)
	}
	latNetworks, _ := respLat["networks"].(map[string]any)
	latNet, _ := latNetworks["n-latency"].(map[string]any)
	if latNet["ip"] != "223.5.5.5" {
		t.Fatalf("expected missing entry IP backfilled in latency mode, got %+v", latNet)
	}
	storedLat, _ := dataRepo.GetNodesByIDs(context.Background(), []string{"n-latency"})
	if storedLat["n-latency"]["network"].(map[string]any)["ip"] != "223.5.5.5" {
		t.Fatalf("expected persisted entry IP for n-latency, got %+v", storedLat["n-latency"])
	}
}

func TestHandleNodesTcpingWithIncludeEntry(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	tcpPort := ln.Addr().(*net.TCPAddr).Port

	dohSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Answer": []map[string]any{{"type": 1, "data": "104.16.1.1"}},
		})
	}))
	defer dohSrv.Close()

	ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"status": "success", "query": "104.16.1.1", "countryCode": "US", "country": "United States", "as": "AS13335 Cloudflare, Inc.", "org": "Cloudflare", "isp": "Cloudflare"},
		})
	}))
	defer ipAPISrv.Close()

	rt, dataRepo := newTestProbeRouter(t, dohSrv.URL, ipAPISrv.URL)
	if err := dataRepo.PutManualNode(context.Background(), map[string]any{
		"id":      "n-tcp",
		"name":    "TcpNode",
		"url":     "trojan://pw@cdn.example.com:443#TcpNode",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutManualNode n-tcp: %v", err)
	}

	payload, _ := json.Marshal(map[string]any{
		"targets":      []map[string]any{{"id": "n-tcp", "host": "127.0.0.1", "port": tcpPort}},
		"timeoutMs":    2000,
		"persist":      true,
		"includeEntry": true,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/tcping", bytes.NewReader(payload))
	rec := httptest.NewRecorder()
	rt.handleNodesTcping(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from handleNodesTcping, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode tcping response: %v", err)
	}
	networks, _ := resp["networks"].(map[string]any)
	netObj, _ := networks["n-tcp"].(map[string]any)
	if netObj["ip"] != "104.16.1.1" || netObj["networkType"] != "cdn" {
		t.Fatalf("expected concurrent entry IP & CDN classification in tcping response, got %+v", netObj)
	}

	stored, _ := dataRepo.GetNodesByIDs(context.Background(), []string{"n-tcp"})
	storedNet, _ := stored["n-tcp"]["network"].(map[string]any)
	storedProbe, _ := stored["n-tcp"]["probe"].(map[string]any)
	if storedNet["ip"] != "104.16.1.1" || storedProbe["status"] != "ok" {
		t.Fatalf("expected both probe and network persisted for n-tcp, got probe=%+v net=%+v", storedProbe, storedNet)
	}
}

func TestEphemeralProbeTargetsReturnNetworksWithoutDBWrite(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	tcpPort := ln.Addr().(*net.TCPAddr).Port

	dohSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Answer": []map[string]any{{"type": 1, "data": "223.5.5.5"}},
		})
	}))
	defer dohSrv.Close()

	ipAPISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"status": "success", "query": "223.5.5.5", "countryCode": "CN", "country": "China", "as": "AS37963 Alibaba", "org": "Alibaba", "isp": "Alibaba"},
		})
	}))
	defer ipAPISrv.Close()

	rt, dataRepo := newTestProbeRouter(t, dohSrv.URL, ipAPISrv.URL)
	ephemeralURL := "hysteria2://secret@ephemeral.example.com:443#PreviewNode"

	// 1. POST /api/agent/probe for ephemeral target with persist=false, includeEntry=true
	rt.agentProbeTestHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"probeCore": "sing-box",
			"results": []map[string]any{
				{
					"id":         ephemeralURL,
					"ok":         true,
					"latencyMs":  95,
					"probeMode":  "core",
					"coreEngine": "sing-box",
					"exitIp":     "149.18.1.2",
					"country":    "SG",
					"asn":        "AS45102",
					"org":        "Alibaba SG",
				},
			},
		})
	})

	agentBody, _ := json.Marshal(map[string]any{
		"targets":      []map[string]any{{"id": ephemeralURL, "name": "PreviewNode", "url": ephemeralURL}},
		"mode":         "geo",
		"includeEntry": true,
		"persist":      false,
	})
	reqAgent := httptest.NewRequest(http.MethodPost, "/api/agent/probe", bytes.NewReader(agentBody))
	clonedAgent := reqAgent.Clone(reqAgent.Context())
	clonedAgent.URL.Path = "/api/v1/probe"
	recAgent := httptest.NewRecorder()
	rt.handleAgentProbeControlPlane(recAgent, reqAgent, clonedAgent)
	if recAgent.Code != http.StatusOK {
		t.Fatalf("expected 200 from ephemeral agent probe, got %d: %s", recAgent.Code, recAgent.Body.String())
	}

	var agentResp map[string]any
	if err := json.Unmarshal(recAgent.Body.Bytes(), &agentResp); err != nil {
		t.Fatalf("decode agent response: %v", err)
	}
	probesMap, _ := agentResp["probes"].(map[string]any)
	probeEntry, _ := probesMap[ephemeralURL].(map[string]any)
	if probeEntry["status"] != "ok" || probeEntry["latency"].(float64) != 95 {
		t.Fatalf("expected ephemeral probe entry, got %+v", probeEntry)
	}
	netMap, _ := agentResp["networks"].(map[string]any)
	netEntry, _ := netMap[ephemeralURL].(map[string]any)
	if netEntry["ip"] != "223.5.5.5" || netEntry["exitIp"] != "149.18.1.2" || netEntry["isRelay"] != true {
		t.Fatalf("expected merged ephemeral entry+exit relay classification, got %+v", netEntry)
	}

	// 2. POST /api/nodes/tcping for ephemeral target with includeEntry=true, persist=false
	tcpID := "preview-tcp-1"
	tcpBody, _ := json.Marshal(map[string]any{
		"targets":      []map[string]any{{"id": tcpID, "host": "127.0.0.1", "port": tcpPort, "url": ephemeralURL}},
		"timeoutMs":    2000,
		"persist":      false,
		"includeEntry": true,
	})
	reqTCP := httptest.NewRequest(http.MethodPost, "/api/nodes/tcping", bytes.NewReader(tcpBody))
	recTCP := httptest.NewRecorder()
	rt.handleNodesTcping(recTCP, reqTCP)
	if recTCP.Code != http.StatusOK {
		t.Fatalf("expected 200 from ephemeral tcping, got %d: %s", recTCP.Code, recTCP.Body.String())
	}

	var tcpResp map[string]any
	if err := json.Unmarshal(recTCP.Body.Bytes(), &tcpResp); err != nil {
		t.Fatalf("decode tcping response: %v", err)
	}
	if tcpResp["persistedCount"].(float64) != 0 {
		t.Fatalf("expected persistedCount=0 for persist=false, got %v", tcpResp["persistedCount"])
	}
	tcpNets, _ := tcpResp["networks"].(map[string]any)
	tcpNet, _ := tcpNets[tcpID].(map[string]any)
	if tcpNet["ip"] != "223.5.5.5" || tcpNet["isRelay"] != true {
		t.Fatalf("expected ephemeral entry network in tcping response, got %+v", tcpNet)
	}
	if stored, _ := dataRepo.GetNodesByIDs(context.Background(), []string{ephemeralURL, tcpID}); len(stored) != 0 {
		t.Fatalf("expected no DB rows created for ephemeral targets, got %+v", stored)
	}
}

func TestNodeProbeConfigPersistenceAndSpeedErrorPassthrough(t *testing.T) {
	rt, _ := newTestProbeRouter(t, "", "")

	// 1. Save valid nodeProbeConfig with preferences scope
	saveBody, _ := json.Marshal(map[string]any{
		"nodeProbeConfig": map[string]any{
			"preset":           "speed",
			"engine":           "mihomo",
			"testUrl":          "https://cp.cloudflare.com/generate_204",
			"downloadUrl":      "https://cachefly.cachefly.net/10mb.test",
			"speedConcurrency": 4,
			"speedTimeoutSec":  15,
		},
	})
	reqSave := httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewReader(saveBody))
	reqSave.Header.Set("X-MiHub-Save-Scope", "preferences")
	recSave := httptest.NewRecorder()
	rt.handleSettingsSave(recSave, reqSave)
	if recSave.Code != http.StatusOK {
		t.Fatalf("expected 200 saving nodeProbeConfig, got %d: %s", recSave.Code, recSave.Body.String())
	}

	var saveResp map[string]any
	if err := json.Unmarshal(recSave.Body.Bytes(), &saveResp); err != nil {
		t.Fatalf("decode save response: %v", err)
	}
	dataMap, _ := saveResp["data"].(map[string]any)
	npc, _ := dataMap["nodeProbeConfig"].(map[string]any)
	if npc["preset"] != "speed" || npc["engine"] != "mihomo" || npc["downloadUrl"] != "https://cachefly.cachefly.net/10mb.test" {
		t.Fatalf("unexpected persisted nodeProbeConfig: %+v", npc)
	}

	// 2. Reject invalid preset, engine, and non-HTTP downloadUrl
	badEngineBody, _ := json.Marshal(map[string]any{
		"nodeProbeConfig": map[string]any{
			"engine": "invalid-engine",
		},
	})
	reqBadEngine := httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewReader(badEngineBody))
	recBadEngine := httptest.NewRecorder()
	rt.handleSettingsSave(recBadEngine, reqBadEngine)
	if recBadEngine.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid engine, got %d: %s", recBadEngine.Code, recBadEngine.Body.String())
	}
	badBody, _ := json.Marshal(map[string]any{
		"nodeProbeConfig": map[string]any{
			"preset": "invalid-tier",
		},
	})
	reqBad := httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewReader(badBody))
	recBad := httptest.NewRecorder()
	rt.handleSettingsSave(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid preset, got %d: %s", recBad.Code, recBad.Body.String())
	}

	badURLBody, _ := json.Marshal(map[string]any{
		"nodeProbeConfig": map[string]any{
			"downloadUrl": "ftp://example.com/file.bin",
		},
	})
	reqBadURL := httptest.NewRequest(http.MethodPost, "/api/settings", bytes.NewReader(badURLBody))
	recBadURL := httptest.NewRecorder()
	rt.handleSettingsSave(recBadURL, reqBadURL)
	if recBadURL.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid downloadUrl scheme, got %d: %s", recBadURL.Code, recBadURL.Body.String())
	}

	// 3. Preserve speedError from agent probe response in probes map
	targetURL := "vless://uuid@speed-err.example.com:443#SpeedErr"
	rt.agentProbeTestHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"success":   true,
			"probeCore": "sing-box",
			"results": []map[string]any{
				{
					"id":         targetURL,
					"url":        targetURL,
					"ok":         true,
					"latencyMs":  289,
					"probeMode":  "core",
					"coreEngine": "sing-box",
					"speedMbps":  0,
					"speedError": "HTTP 403",
				},
			},
		})
	})

	probeBody, _ := json.Marshal(map[string]any{
		"targets": []map[string]any{{"id": targetURL, "url": targetURL}},
		"mode":    "speed",
		"persist": false,
	})
	reqProbe := httptest.NewRequest(http.MethodPost, "/api/agent/probe", bytes.NewReader(probeBody))
	cloned := reqProbe.Clone(reqProbe.Context())
	cloned.URL.Path = "/api/v1/probe"
	recProbe := httptest.NewRecorder()
	rt.handleAgentProbeControlPlane(recProbe, reqProbe, cloned)
	if recProbe.Code != http.StatusOK {
		t.Fatalf("expected 200 from probe control plane, got %d: %s", recProbe.Code, recProbe.Body.String())
	}

	var probeResp map[string]any
	if err := json.Unmarshal(recProbe.Body.Bytes(), &probeResp); err != nil {
		t.Fatalf("decode probe response: %v", err)
	}
	probes, _ := probeResp["probes"].(map[string]any)
	entry, _ := probes[targetURL].(map[string]any)
	if entry["speedError"] != "HTTP 403" {
		t.Fatalf("expected speedError='HTTP 403' in probes response, got %+v", entry)
	}
}
