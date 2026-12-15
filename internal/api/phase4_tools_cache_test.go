package api_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/subscription"
)

func TestPhase4FetcherProxyRetryTitleAndProtectiveCache(t *testing.T) {
	// 1. BuildFetchProxyURL ?url= + ua= injection
	proxied := subscription.BuildFetchProxyURL("https://proxy.example.com/get?url=", "https://sub.example/a?x=1&y=2", "ClashMeta/1.18")
	if !strings.Contains(proxied, "ua=ClashMeta%2F1.18&url=https%3A%2F%2Fsub.example%2Fa%3Fx%3D1%26y%3D2") {
		t.Fatalf("unexpected BuildFetchProxyURL output: %q", proxied)
	}

	// 2. Retry/backoff on 503 + Profile-Title base64 decoding
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte("Airport-Alpha")))
		raw := "trojan://pw@1.1.1.1:443?sni=a.example#Node1"
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(raw))))
	}))
	defer srv.Close()

	res := subscription.FetchSubscription(t.Context(), map[string]any{
		"id":              "sub-r",
		"url":             srv.URL + "/feed",
		"enableNodeCache": true,
	}, subscription.FetchSubscriptionOptions{
		AllowPrivate: true,
	})
	if !res.Success || hits.Load() != 2 || res.DetectedName != "Airport-Alpha" {
		t.Fatalf("expected retry success on 2nd attempt with Profile-Title Airport-Alpha, got success=%v hits=%d name=%q err=%q",
			res.Success, hits.Load(), res.DetectedName, res.Error)
	}
}

func TestPhase4CooldownCacheToolsAndPublicPreview(t *testing.T) {
	inst := startBatch2App(t)
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})
	base := inst.BaseURL()

	var upstreamHits atomic.Int32
	var failSub atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			upstreamHits.Add(1)
			if failSub.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.Header().Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte("MyAirport")))
			raw := strings.Join([]string{
				"ss://YWVzLTI1Ni1nY206cGFzcw@1.1.1.1:8388#HK-1",
				"ss://YWVzLTI1Ni1nY206cGFzcw@2.2.2.2:8388#US-2",
			}, "\n")
			_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(raw))))
		case "/direct":
			if r.Header.Get("X-Custom-Hdr") != "ok" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("trojan://pw@3.3.3.3:443#DirectKeep\ntrojan://pw@4.4.4.4:443#DirectDrop"))
		case "/noisy":
			_, _ = w.Write([]byte("<html><head><title>Just a moment...</title></head></html>"))
		case "/clean":
			_, _ = w.Write([]byte("<html><head><title>Fast &amp; Clean Cloud</title></head></html>"))
		}
	}))
	defer srv.Close()

	// Create manual node, subscription, public profile with gentle cooldown
	code, nRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "ManualDemo",
		"url":  "trojan://pw@9.9.9.9:443#ManualDemo",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node: %d %+v", code, nRes)
	}
	manualID := nRes["data"].(map[string]any)["id"].(string)

	code, sRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name":            "UpSub4",
		"url":             srv.URL + "/sub",
		"enableNodeCache": true,
		"disabledNodes":   []string{"US-2"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub: %d %+v", code, sRes)
	}
	subID := sRes["data"].(map[string]any)["id"].(string)

	// 1. /api/node-count with persist:false leaves DB untouched, then persist:true stores detectedName
	code, nc1 := doAdminJSON(t, base, http.MethodPost, "/api/node-count", map[string]any{
		"url":            srv.URL + "/sub",
		"subscriptionId": subID,
		"persist":        false,
	})
	if code != http.StatusOK || nc1["success"] != true {
		t.Fatalf("node_count persist:false failed: %d %+v", code, nc1)
	}
	code, dataAfterNoPersist := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("get data failed: %d", code)
	}
	for _, item := range dataAfterNoPersist["resources"].([]any) {
		m := item.(map[string]any)
		if m["id"] == subID && m["detectedName"] != nil && m["detectedName"] != "" {
			t.Fatalf("expected persist:false not to persist detectedName, got %+v", m)
		}
	}

	code, nc2 := doAdminJSON(t, base, http.MethodPost, "/api/node-count", map[string]any{
		"url":            srv.URL + "/sub",
		"subscriptionId": subID,
		"persist":        true,
	})
	if code != http.StatusOK || nc2["data"].(map[string]any)["detectedName"] != "MyAirport" {
		t.Fatalf("expected persist:true detectedName MyAirport, got %d %+v", code, nc2)
	}

	// 2. /api/subscription-nodes: manual node ID, single sub disabledCount, direct URL customHeaders + exclude
	code, snManual := doAdminJSON(t, base, http.MethodPost, "/api/subscription-nodes", map[string]any{
		"subscriptionId": manualID,
	})
	if code != http.StatusOK || snManual["success"] != true || snManual["totalCount"].(float64) != 1 {
		t.Fatalf("expected manual node preview success, got %d %+v", code, snManual)
	}

	code, snSub := doAdminJSON(t, base, http.MethodPost, "/api/subscription-nodes", map[string]any{
		"subscriptionId": subID,
	})
	if code != http.StatusOK || snSub["disabledCount"].(float64) != 1 {
		t.Fatalf("expected single sub disabledCount=1, got %d %+v", code, snSub)
	}

	code, snDirect := doAdminJSON(t, base, http.MethodPost, "/api/subscription-nodes", map[string]any{
		"url":           srv.URL + "/direct",
		"customHeaders": map[string]any{"X-Custom-Hdr": "ok"},
		"exclude":       "DirectDrop",
	})
	if code != http.StatusOK || snDirect["success"] != true || snDirect["totalCount"].(float64) != 1 {
		t.Fatalf("expected direct url with customHeaders+exclude to yield 1 node, got %d %+v", code, snDirect)
	}

	// 3. /api/detect-airport-name noisy rejection + html unescape (fetches root '/' of origin)
	noisyAirportSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><head><title>Just a moment...</title></head></html>"))
	}))
	defer noisyAirportSrv.Close()
	cleanAirportSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html><head><title>Fast &amp; Clean Cloud</title></head></html>"))
	}))
	defer cleanAirportSrv.Close()

	code, noisyRes := doAdminJSON(t, base, http.MethodPost, "/api/detect-airport-name", map[string]any{
		"url": noisyAirportSrv.URL + "/sub?token=1",
	})
	if code != http.StatusOK || noisyRes["name"] != "" {
		t.Fatalf("expected noisy title rejected, got %d %+v", code, noisyRes)
	}
	code, cleanRes := doAdminJSON(t, base, http.MethodPost, "/api/detect-airport-name", map[string]any{
		"url": cleanAirportSrv.URL + "/sub?token=1",
	})
	if code != http.StatusOK || cleanRes["name"] != "Fast & Clean Cloud" {
		t.Fatalf("expected unescaped clean title, got %d %+v", code, cleanRes)
	}

	// 4. Create public profile and test gentle cooldown cached response + public preview MISS -> HIT + invalidation
	code, pRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":             "Pub4",
		"linkId":           "pub4",
		"isPublic":         true,
		"enabled":          true,
		"subscriptions":    []string{subID},
		"manualNodes":      []string{manualID},
		"fetchMinInterval": 10,
		"fetchLimitMode":   "cache",
	})
	if code != http.StatusCreated {
		t.Fatalf("create pub4: %d %+v", code, pRes)
	}
	profUUID, _ := pRes["data"].(map[string]any)["id"].(string)
	_, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken":     "sub4",
		"enablePublicPage": true,
	})

	// Gentle cooldown: first fetch caches rendered response; second fetch with upstream failing returns cached HIT without hitting upstream
	failSub.Store(false)
	hitsBefore := upstreamHits.Load()
	r1, _ := http.NewRequest(http.MethodGet, base+"/sub4/pub4?target=clash", nil)
	r1.Header.Set("User-Agent", "clash-verge/v1.7.7")
	resp1, err := http.DefaultClient.Do(r1)
	if err != nil {
		t.Fatalf("sub fetch 1: %v", err)
	}
	_ = resp1.Body.Close()

	failSub.Store(true)
	r2, _ := http.NewRequest(http.MethodGet, base+"/sub4/pub4?target=clash", nil)
	r2.Header.Set("User-Agent", "clash-verge/v1.7.7")
	resp2, err := http.DefaultClient.Do(r2)
	if err != nil {
		t.Fatalf("sub fetch 2: %v", err)
	}
	_ = resp2.Body.Close()
	if resp2.Header.Get("X-MiHub-Rate-Limit") != "cache" || resp2.Header.Get("X-Cache-Status") != "HIT" {
		t.Fatalf("expected cooldown HIT, got ratelimit=%q cache=%q", resp2.Header.Get("X-MiHub-Rate-Limit"), resp2.Header.Get("X-Cache-Status"))
	}
	if upstreamHits.Load() > hitsBefore+1 {
		t.Fatalf("expected cooldown response cache to avoid extra upstream calls")
	}

	// Public preview MISS -> HIT + subscriptions breakdown + invalidation on settings patch
	failSub.Store(false)
	prevReq1, _ := http.NewRequest(http.MethodPost, base+"/api/public/preview", strings.NewReader(`{"profileId":"pub4"}`))
	prevReq1.Header.Set("Content-Type", "application/json")
	pr1, err := http.DefaultClient.Do(prevReq1)
	if err != nil {
		t.Fatalf("preview 1: %v", err)
	}
	var pvMap map[string]any
	_ = json.NewDecoder(pr1.Body).Decode(&pvMap)
	_ = pr1.Body.Close()
	if pr1.Header.Get("X-MiHub-Edge-Cache") != "MISS" || len(pvMap["subscriptions"].([]any)) != 1 {
		t.Fatalf("expected preview MISS & 1 subscription breakdown, header=%q body=%+v", pr1.Header.Get("X-MiHub-Edge-Cache"), pvMap)
	}

	prevReq2, _ := http.NewRequest(http.MethodPost, base+"/api/public/preview", strings.NewReader(`{"profileId":"pub4"}`))
	prevReq2.Header.Set("Content-Type", "application/json")
	pr2, _ := http.DefaultClient.Do(prevReq2)
	_ = pr2.Body.Close()
	if pr2.Header.Get("X-MiHub-Edge-Cache") != "HIT" {
		t.Fatalf("expected preview HIT, got %q", pr2.Header.Get("X-MiHub-Edge-Cache"))
	}

	// Wait briefly to confirm invalidateNodeCaches clears preview cache after mutation
	_, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"subPortalNotice": "Updated " + time.Now().Format("150405"),
	})
	prevReq3, _ := http.NewRequest(http.MethodPost, base+"/api/public/preview", strings.NewReader(`{"profileId":"pub4"}`))
	prevReq3.Header.Set("Content-Type", "application/json")
	pr3, _ := http.DefaultClient.Do(prevReq3)
	_ = pr3.Body.Close()
	if pr3.Header.Get("X-MiHub-Edge-Cache") != "MISS" {
		t.Fatalf("expected preview cache invalidated to MISS after settings mutation, got %q", pr3.Header.Get("X-MiHub-Edge-Cache"))
	}

	// Public preview must NOT accept internal UUID
	prevReqUUID, _ := http.NewRequest(http.MethodPost, base+"/api/public/preview", strings.NewReader(`{"profileId":"`+profUUID+`"}`))
	prevReqUUID.Header.Set("Content-Type", "application/json")
	prUUID, err := http.DefaultClient.Do(prevReqUUID)
	if err != nil {
		t.Fatalf("preview uuid: %v", err)
	}
	_ = prUUID.Body.Close()
	if prUUID.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for public preview with internal UUID %q, got %d", profUUID, prUUID.StatusCode)
	}
}

func TestNodeCountAndBatchUpdateSyncProtectiveCache(t *testing.T) {
	inst := startBatch2App(t)
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})
	base := inst.BaseURL()

	var failUpstream atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		raw := strings.Join([]string{
			"ss://YWVzLTI1Ni1nY206cGFzcw@1.1.1.1:8388#HK-1",
			"ss://YWVzLTI1Ni1nY206cGFzcw@2.2.2.2:8388#US-2",
		}, "\n")
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(raw))))
	}))
	defer srv.Close()

	code, sRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name":            "ProtectedSub",
		"url":             srv.URL + "/sub",
		"enableNodeCache": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub: %d %+v", code, sRes)
	}
	subID := sRes["data"].(map[string]any)["id"].(string)

	findSubInData := func() map[string]any {
		t.Helper()
		c, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
		if c != http.StatusOK {
			t.Fatalf("get data: %d %+v", c, dataRes)
		}
		for _, raw := range dataRes["resources"].([]any) {
			m := raw.(map[string]any)
			if m["id"] == subID {
				return m
			}
		}
		t.Fatalf("subscription %q not found in /api/data", subID)
		return nil
	}

	// 1. Single-card /api/node-count with persist:true populates protective cache and returns cache metadata
	code, ncOK := doAdminJSON(t, base, http.MethodPost, "/api/node-count", map[string]any{
		"url":            srv.URL + "/sub",
		"subscriptionId": subID,
		"persist":        true,
	})
	if code != http.StatusOK || ncOK["success"] != true {
		t.Fatalf("node-count ok failed: %d %+v", code, ncOK)
	}
	ncData := ncOK["data"].(map[string]any)
	cacheUpdatedAt, _ := ncData["nodeCacheUpdatedAt"].(string)
	initialLastUpdate, _ := ncData["lastUpdate"].(string)
	if ncData["nodeCount"].(float64) != 2 || cacheUpdatedAt == "" || initialLastUpdate == "" || ncData["nodeCacheCount"].(float64) != 2 {
		t.Fatalf("unexpected node-count success data: %+v", ncData)
	}

	subAfterOK := findSubInData()
	if subAfterOK["configVersion"].(float64) != 1 ||
		subAfterOK["nodeCacheUpdatedAt"] != cacheUpdatedAt ||
		subAfterOK["nodeCacheCount"].(float64) != 2 ||
		subAfterOK["lastUpdate"] != initialLastUpdate {
		t.Fatalf("unexpected /api/data state after node-count ok: %+v", subAfterOK)
	}

	// 2. Subsequent upstream 502 triggers protective cache fallback on /api/node-count
	time.Sleep(15 * time.Millisecond)
	failUpstream.Store(true)
	code, ncFail := doAdminJSON(t, base, http.MethodPost, "/api/node-count", map[string]any{
		"url":            srv.URL + "/sub",
		"subscriptionId": subID,
		"persist":        true,
	})
	if code != http.StatusOK || ncFail["success"] != false || ncFail["protectiveCache"] != true {
		t.Fatalf("expected protectiveCache failure response, got %d %+v", code, ncFail)
	}
	failLastUpdate, _ := ncFail["lastUpdate"].(string)
	if failLastUpdate == "" || failLastUpdate == cacheUpdatedAt {
		t.Fatalf("expected newer attempt lastUpdate != cacheUpdatedAt, got lastUpdate=%q cacheUpdatedAt=%q", failLastUpdate, cacheUpdatedAt)
	}
	if ncFail["nodeCacheUpdatedAt"] != cacheUpdatedAt || ncFail["nodeCacheCount"].(float64) != 2 {
		t.Fatalf("expected preserved cache metadata on fallback, got %+v", ncFail)
	}

	subAfterFail := findSubInData()
	if subAfterFail["nodeCount"].(float64) != 2 ||
		subAfterFail["nodeCacheUpdatedAt"] != cacheUpdatedAt ||
		subAfterFail["nodeCacheCount"].(float64) != 2 ||
		subAfterFail["lastUpdate"] != failLastUpdate ||
		strings.TrimSpace(subAfterFail["lastError"].(string)) == "" {
		t.Fatalf("unexpected /api/data state after protective fallback: %+v", subAfterFail)
	}

	// 3. /api/batch-update-nodes marks protective fallback as failedUpdates while returning cache metadata
	time.Sleep(15 * time.Millisecond)
	code, batchRes := doAdminJSON(t, base, http.MethodPost, "/api/batch-update-nodes", map[string]any{
		"subscriptionIds": []string{subID},
	})
	if code != http.StatusOK {
		t.Fatalf("batch-update-nodes failed: %d %+v", code, batchRes)
	}
	summary := batchRes["summary"].(map[string]any)
	if summary["successfulUpdates"].(float64) != 0 || summary["failedUpdates"].(float64) != 1 {
		t.Fatalf("unexpected batch summary on protective fallback: %+v", summary)
	}
	results := batchRes["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("expected 1 batch result, got %+v", results)
	}
	item := results[0].(map[string]any)
	batchLastUpdated, _ := item["lastUpdated"].(string)
	if item["success"] != false ||
		item["protectiveCache"] != true ||
		strings.TrimSpace(item["error"].(string)) == "" ||
		batchLastUpdated == "" ||
		batchLastUpdated == cacheUpdatedAt ||
		item["nodeCacheUpdatedAt"] != cacheUpdatedAt ||
		item["nodeCacheCount"].(float64) != 2 {
		t.Fatalf("unexpected batch item on protective fallback: %+v", item)
	}

	subAfterBatch := findSubInData()
	if subAfterBatch["configVersion"].(float64) != 1 {
		t.Fatalf("expected configVersion unchanged at 1, got %+v", subAfterBatch)
	}
}

func TestRuleTemplatesValidationAndBackupRestoreNotifySync(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// 1. Save a valid INI rule template -> 200
	validTpl := map[string]any{
		"id":      "valid-1",
		"name":    "Valid INI",
		"content": "[custom]\ncustom_proxy_group=PROXY`select`.*\n",
		"enabled": true,
	}
	code, saveRes := doAdminJSON(t, base, http.MethodPost, "/api/rule-templates", map[string]any{
		"templates": []any{validTpl},
	})
	if code != http.StatusOK || saveRes["success"] != true {
		t.Fatalf("expected valid rule template save 200, got %d %+v", code, saveRes)
	}

	// 2. Submit invalid template missing INI section header -> 400 and preserves previous valid template
	code, badRes := doAdminJSON(t, base, http.MethodPost, "/api/rule-templates", map[string]any{
		"templates": []any{
			map[string]any{
				"id":      "bad-yaml",
				"name":    "Headerless Draft",
				"content": "proxies:\n  - name: demo\n",
				"enabled": true,
			},
		},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting template without INI section header, got %d %+v", code, badRes)
	}
	code, listRes := doAdminJSON(t, base, http.MethodGet, "/api/rule-templates", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/rule-templates failed: %d", code)
	}
	items := listRes["data"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "valid-1" {
		t.Fatalf("expected existing valid template untouched after 400 rejection, got %+v", items)
	}

	// 2b. Save a valid Clash YAML custom template -> 200 and normalized type=yaml
	yamlTpl := map[string]any{
		"id":      "clash-yaml-1",
		"name":    "Clash YAML Template",
		"type":    "yaml",
		"content": "proxy-groups:\n  - name: PROXY\n    type: select\n    proxies:\n      - \"<%proxies%>\"\n      - DIRECT\nrules:\n  - \"<%rules%>\"\n",
		"enabled": true,
	}
	code, yamlRes := doAdminJSON(t, base, http.MethodPost, "/api/rule-templates", map[string]any{
		"templates": []any{validTpl, yamlTpl},
	})
	if code != http.StatusOK || yamlRes["success"] != true {
		t.Fatalf("expected valid Clash YAML template save 200, got %d %+v", code, yamlRes)
	}
	yamlList := yamlRes["data"].([]any)
	if len(yamlList) != 2 || yamlList[1].(map[string]any)["type"] != "yaml" {
		t.Fatalf("expected second template type=yaml, got %+v", yamlList)
	}

	// 3. Backup restore preserves target github settings and re-syncs Agent Notify config
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"github": map[string]any{
			"token": "ghp_target_secret_keep",
			"proxy": "https://ghproxy.target.local/",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("seed target github settings failed: %d", code)
	}

	restorePayload := map[string]any{
		"version": 2,
		"app":     "MiHub",
		"type":    "mihub-backup",
		"scope":   "dataAndSettings",
		"data": map[string]any{
			"subscriptions": []any{},
			"profiles":      []any{},
			"ruleTemplates": []any{},
			"settings": map[string]any{
				"fileName": "RestoredHub",
				"github": map[string]any{
					"proxy": "https://ghproxy.target.local/",
					"token": "ghp_restored_token",
				},
				"notifications": map[string]any{
					"enabled": true,
					"agentAlerts": map[string]any{
						"enabled": true,
					},
					"telegram": map[string]any{
						"enabled":  true,
						"botToken": "999888:restored-tg-token",
						"chatId":   "-100999888",
					},
				},
			},
			"agentMasterState": map[string]any{
				"version": "1.0.0",
				"state": map[string]any{
					"notify": map[string]any{
						"enabled":          false,
						"telegramBotToken": "",
					},
				},
			},
		},
	}
	code, rRes := doAdminJSON(t, base, http.MethodPost, "/api/backup/restore", map[string]any{
		"scope":   "dataAndSettings",
		"payload": restorePayload,
	})
	if code != http.StatusOK || rRes["success"] != true {
		t.Fatalf("backup restore failed: %d %+v", code, rRes)
	}

	// Verify github settings survived restore
	code, settingsRes := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings failed: %d", code)
	}
	ghMap, _ := settingsRes["github"].(map[string]any)
	if ghMap == nil || ghMap["proxy"] != "https://ghproxy.target.local/" || ghMap["hasToken"] != true {
		t.Fatalf("expected target github proxy and hasToken preserved after restore, got %+v", settingsRes["github"])
	}

	// Verify MasterServer Agent Notify config synced from restored settings.notifications
	notifCfg := inst.Master().NotifyConfig()
	if !notifCfg.Enabled || notifCfg.TelegramBotToken != "999888:restored-tg-token" || notifCfg.TelegramChatID != "-100999888" {
		t.Fatalf("expected MasterServer NotifyConfig re-synced from restored settings, got %+v", notifCfg)
	}
}
