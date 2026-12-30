package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func doShareHTTP(t *testing.T, method, rawURL, ip, ua, accept string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest(method, rawURL, nil)
	if err != nil {
		t.Fatalf("NewRequest(%s %s): %v", method, rawURL, err)
	}
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	if ip != "" {
		req.Header.Set("X-Real-IP", ip)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Do(%s %s): %v", method, rawURL, err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(bodyBytes)
}

func seedShareTestProfile(t *testing.T, base string, isPublic bool, linkID string) (nodeID, profileID string) {
	t.Helper()
	code, nodeRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "ShareTestNode",
		"url":  "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls&type=tcp#ShareTestNode",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node failed: %d %+v", code, nodeRes)
	}
	nodeID = nodeRes["data"].(map[string]any)["id"].(string)

	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":        "MainGroup",
		"enabled":     true,
		"manualNodes": []string{nodeID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profileID = profRes["data"].(map[string]any)["id"].(string)
	return nodeID, profileID
}

func TestProfileSharesCRUDValidationAndCollisions(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"subFetchMinInterval": 0,
	})
	if code != http.StatusOK {
		t.Fatalf("patch settings failed: %d", code)
	}

	// Seed an existing standard user with token "globaltok" for collision testing
	code, existingUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email": "ExistingUser",
		"token": "globaltok",
	})
	if code != http.StatusCreated {
		t.Fatalf("create existing user failed: %d %+v", code, existingUserRes)
	}

	_, profID := seedShareTestProfile(t, base, false, "")

	// 1. Auto-generated token temporary user
	code, createRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "Friend link",
		"kind":   "temporary",
		"planId": profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create temporary user failed: %d %+v", code, createRes)
	}
	sh1 := createRes["data"].(map[string]any)
	sh1ID := sh1["member"].(map[string]any)["id"].(string)
	sh1Tok := sh1["subscription"].(map[string]any)["token"].(string)
	if len(sh1Tok) < 8 {
		t.Fatalf("expected non-empty auto token, got %q", sh1Tok)
	}

	// 2. Collision & reserved token checks
	for _, badTok := range []string{"GLOBALTOK", "api", "sub", strings.ToUpper(sh1Tok), "bad token!"} {
		c, res := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
			"email":  "BadTok",
			"kind":   "temporary",
			"token":  badTok,
			"planId": profID,
		})
		if c != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting token %q, got %d %+v", badTok, c, res)
		}
	}

	// 3. Second user with custom token and verify GET /api/data reports userCount=2
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "CustomShare99",
		"kind":   "temporary",
		"token":  "customshare99",
		"planId": profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create customshare99 failed: %d", code)
	}

	code, listRes := doAdminJSON(t, base, http.MethodGet, "/api/members?kind=temporary", nil)
	if code != http.StatusOK {
		t.Fatalf("list temporary users failed: %d", code)
	}
	shares := listRes["data"].([]any)
	if len(shares) != 2 {
		t.Fatalf("expected 2 temporary users, got %d", len(shares))
	}

	code, dataRes := doAdminJSON(t, base, http.MethodGet, "/api/data", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/data failed: %d", code)
	}
	profs := dataRes["profiles"].([]any)
	if int(profs[0].(map[string]any)["userCount"].(float64)) != 2 {
		t.Fatalf("expected userCount=2 in /api/data, got %v", profs[0].(map[string]any)["userCount"])
	}

	// 4. Rotate token immediately invalidates old token and activates new token
	code, rotRes := doAdminJSON(t, base, http.MethodPost, "/api/members/"+sh1ID+"/rotate-token", nil)
	if code != http.StatusOK {
		t.Fatalf("rotate token failed: %d %+v", code, rotRes)
	}
	newTok := rotRes["data"].(map[string]any)["subscription"].(map[string]any)["token"].(string)
	if newTok == sh1Tok {
		t.Fatalf("expected rotated token to differ from %q", sh1Tok)
	}
	oldResp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+sh1Tok+"?target=nodes", "1.2.3.4", "clash-verge/v2.0.0", "", nil)
	if oldResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected old token 404 after rotation, got %d", oldResp.StatusCode)
	}
	newResp, newBody := doShareHTTP(t, http.MethodGet, base+"/sub/"+newTok+"?target=nodes", "1.2.3.4", "clash-verge/v2.0.0", "", nil)
	if newResp.StatusCode != http.StatusOK || !strings.Contains(newBody, "ShareTestNode") {
		t.Fatalf("expected rotated token 200 with node, got %d %q", newResp.StatusCode, newBody)
	}

	// 5. Delete user stops access immediately
	code, _ = doAdminJSON(t, base, http.MethodDelete, "/api/members/"+sh1ID, nil)
	if code != http.StatusOK {
		t.Fatalf("delete user failed: %d", code)
	}
	delResp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+newTok+"?target=nodes", "1.2.3.4", "clash-verge/v2.0.0", "", nil)
	if delResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected deleted user sub 404, got %d", delResp.StatusCode)
	}
}

func TestProfileShareBurnAfterReadingConcurrencyAndGraceWindow(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	_, profID := seedShareTestProfile(t, base, false, "")

	// Part A: 10 parallel requests to burnAfterRead temporary user with graceSeconds=0 -> strictly 1 succeeds
	code, burnRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":         "BurnRace",
		"kind":          "temporary",
		"token":         "burnrace1",
		"burnAfterRead": true,
		"graceSeconds":  0,
		"planId":        profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create burn user failed: %d %+v", code, burnRes)
	}
	burnID := burnRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	var wg sync.WaitGroup
	var okCount atomic.Int32
	var denyCount atomic.Int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ip := fmt.Sprintf("10.1.0.%d", idx+1)
			resp, body := doShareHTTP(t, http.MethodGet, base+"/sub/burnrace1?target=nodes", ip, "clash-verge/v2.0.0", "", nil)
			if resp.StatusCode == http.StatusOK && strings.Contains(body, "ShareTestNode") {
				okCount.Add(1)
			} else if resp.StatusCode == http.StatusNotFound {
				denyCount.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if okCount.Load() != 1 || denyCount.Load() != 9 {
		t.Fatalf("expected strictly 1 OK and 9 denied under concurrency, got ok=%d deny=%d", okCount.Load(), denyCount.Load())
	}

	// Verify status is burned
	_, listRes := doAdminJSON(t, base, http.MethodGet, "/api/members?kind=temporary", nil)
	var burnedSub map[string]any
	for _, raw := range listRes["data"].([]any) {
		it := raw.(map[string]any)
		if it["member"].(map[string]any)["id"] == burnID {
			burnedSub = it["subscription"].(map[string]any)
			break
		}
	}
	if burnedSub == nil || burnedSub["status"] != "burned" || int(burnedSub["usedCount"].(float64)) != 1 {
		t.Fatalf("expected burned status and usedCount=1, got %+v", burnedSub)
	}

	// Part B: Grace window anti-misfire + HEAD + Browser portal non-consumption
	code, graceRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":         "BurnGrace",
		"kind":          "temporary",
		"token":         "burngrace1",
		"burnAfterRead": true,
		"graceSeconds":  60,
		"planId":        profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create grace user failed: %d %+v", code, graceRes)
	}
	graceID := graceRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	// HEAD does not consume
	headResp, _ := doShareHTTP(t, http.MethodHead, base+"/sub/burngrace1?target=nodes", "203.0.113.10", "clash-verge/v2.0.0", "", nil)
	if headResp.StatusCode != http.StatusOK {
		t.Fatalf("expected HEAD 200, got %d", headResp.StatusCode)
	}

	// Browser portal does not consume and includes shareInfo
	portalResp, portalHTML := doShareHTTP(
		t,
		http.MethodGet,
		base+"/sub/burngrace1",
		"203.0.113.10",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36",
		"text/html",
		nil,
	)
	if portalResp.StatusCode != http.StatusOK {
		t.Fatalf("expected portal 200, got %d", portalResp.StatusCode)
	}
	portalPayload := extractPortalPayload(t, portalHTML)
	shareInfo, _ := portalPayload["shareInfo"].(map[string]any)
	if shareInfo == nil || shareInfo["burnAfterRead"] != true || int(shareInfo["usedCount"].(float64)) != 0 {
		t.Fatalf("expected unconsumed burnAfterRead shareInfo in portal, got %+v", shareInfo)
	}

	// First real GET consumes (usedCount -> 1)
	g1, b1 := doShareHTTP(t, http.MethodGet, base+"/sub/burngrace1?target=nodes", "203.0.113.10", "clash-verge/v2.0.0", "", nil)
	if g1.StatusCode != http.StatusOK || !strings.Contains(b1, "ShareTestNode") {
		t.Fatalf("expected first real GET 200, got %d %q", g1.StatusCode, b1)
	}

	// Second GET from same IP+UA within grace window succeeds with X-MiHub-Share-Grace: HIT
	g2, b2 := doShareHTTP(t, http.MethodGet, base+"/sub/burngrace1?target=nodes", "203.0.113.10", "clash-verge/v2.0.0", "", nil)
	if g2.StatusCode != http.StatusOK || g2.Header.Get("X-MiHub-Share-Grace") != "HIT" || !strings.Contains(b2, "ShareTestNode") {
		t.Fatalf("expected grace HIT 200, got %d grace=%q", g2.StatusCode, g2.Header.Get("X-MiHub-Share-Grace"))
	}

	// Different IP or different UA is denied even during grace window
	gDiffIP, _ := doShareHTTP(t, http.MethodGet, base+"/sub/burngrace1?target=nodes", "203.0.113.11", "clash-verge/v2.0.0", "", nil)
	if gDiffIP.StatusCode != http.StatusNotFound {
		t.Fatalf("expected different IP 404, got %d", gDiffIP.StatusCode)
	}
	gDiffUA, _ := doShareHTTP(t, http.MethodGet, base+"/sub/burngrace1?target=nodes", "203.0.113.10", "Shadowrocket/2100", "", nil)
	if gDiffUA.StatusCode != http.StatusNotFound {
		t.Fatalf("expected different UA 404, got %d", gDiffUA.StatusCode)
	}

	// Reset usage invalidates prior grace cache & re-activates temporary user
	code, resetRes := doAdminJSON(t, base, http.MethodPost, "/api/members/"+graceID+"/reset-usage", nil)
	if code != http.StatusOK || int(resetRes["data"].(map[string]any)["subscription"].(map[string]any)["usedCount"].(float64)) != 0 {
		t.Fatalf("expected reset-usage 200 with usedCount=0, got %d %+v", code, resetRes)
	}
	gAfterReset, _ := doShareHTTP(t, http.MethodGet, base+"/sub/burngrace1?target=nodes", "203.0.113.10", "clash-verge/v2.0.0", "", nil)
	if gAfterReset.StatusCode != http.StatusOK || gAfterReset.Header.Get("X-MiHub-Share-Grace") != "" {
		t.Fatalf("expected fresh non-grace pull after reset-usage, got %d grace=%q", gAfterReset.StatusCode, gAfterReset.Header.Get("X-MiHub-Share-Grace"))
	}
}

func TestProfileShareExpiryModesAndAfterFirstUse(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	_, profID := seedShareTestProfile(t, base, false, "")

	// 1. Fixed past date -> immediately expired
	pastMs := time.Now().Add(-1 * time.Hour).UnixMilli()
	code, pastRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":      "ExpFixedPast",
		"kind":       "temporary",
		"token":      "expfixedpast",
		"expireMode": "fixed",
		"expiresAt":  pastMs,
		"planId":     profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create past user failed: %d %+v", code, pastRes)
	}
	if pastRes["data"].(map[string]any)["subscription"].(map[string]any)["status"] != "expired" {
		t.Fatalf("expected expired status, got %v", pastRes["data"].(map[string]any)["subscription"])
	}
	rPast, _ := doShareHTTP(t, http.MethodGet, base+"/sub/expfixedpast?target=nodes", "1.1.1.1", "clash-verge/v2.0.0", "", nil)
	if rPast.StatusCode != http.StatusNotFound {
		t.Fatalf("expected expired user 404, got %d", rPast.StatusCode)
	}

	// 2. after_first_use -> starts as pending with expiresAt == nil, activates on first real GET and syncs to MasterServer
	code, afuRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":             "AfterFirstUse",
		"kind":              "temporary",
		"token":             "afterfirst1",
		"expireMode":        "after_first_use",
		"expireDurationSec": 3600,
		"maxUses":           3,
		"graceSeconds":      0,
		"planId":            profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create after_first_use user failed: %d %+v", code, afuRes)
	}
	afuItem := afuRes["data"].(map[string]any)["subscription"].(map[string]any)
	afuUserID := afuRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)
	if afuItem["status"] != "pending" || afuItem["expiresAt"] != nil {
		t.Fatalf("expected pending subscription with nil expiresAt, got %+v", afuItem)
	}

	rFirst, _ := doShareHTTP(t, http.MethodGet, base+"/sub/afterfirst1?target=nodes", "1.1.1.2", "clash-verge/v2.0.0", "", nil)
	if rFirst.StatusCode != http.StatusOK {
		t.Fatalf("expected first pull 200, got %d", rFirst.StatusCode)
	}
	if !strings.Contains(rFirst.Header.Get("Subscription-Userinfo"), "expire=") {
		t.Fatalf("expected expire= in Subscription-Userinfo header, got %q", rFirst.Header.Get("Subscription-Userinfo"))
	}

	_, listAfter := doAdminJSON(t, base, http.MethodGet, "/api/members?kind=temporary", nil)
	var foundAfter map[string]any
	var foundExpiryMs float64
	for _, raw := range listAfter["data"].([]any) {
		it := raw.(map[string]any)
		mem := it["member"].(map[string]any)
		sub := it["subscription"].(map[string]any)
		if sub["token"] == "afterfirst1" && mem["id"] == afuUserID {
			foundAfter = sub
			foundExpiryMs, _ = mem["expiryTime"].(float64)
		}
	}
	if foundAfter == nil || foundAfter["status"] != "active" || foundAfter["firstUsedAt"] == nil || foundAfter["expiresAt"] == nil || foundExpiryMs <= 0 {
		t.Fatalf("expected active after_first_use user with timestamps synced to member.expiryTime, got sub=%+v expiryTime=%v", foundAfter, foundExpiryMs)
	}
}

func TestProfileSharePasscodeOverridesIPWindowClientPolicyAndCallbackGuard(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Upstream server emitting Subscription-Userinfo traffic header
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=10000; expire=4102444800")
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte("vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls#RemoteNode"))))
	}))
	defer upstreamSrv.Close()

	code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name": "UpSub",
		"url":  upstreamSrv.URL + "/sub",
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub failed: %d %+v", code, subRes)
	}
	subID := subRes["data"].(map[string]any)["id"].(string)

	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "ParentProfile",
		"isPublic":      false,
		"subscriptions": []string{subID},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	// 1. Passcode + Overrides + notice_node failAction
	code, shRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":           "LockedFriend",
		"kind":            "temporary",
		"token":           "lockedshare1",
		"passcode":        "sec123",
		"displayName":     "FriendCustom",
		"lockedTarget":    "clash",
		"hideTrafficInfo": true,
		"failAction":      "notice_node",
		"graceSeconds":    0,
		"planId":          profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create lockedshare1 failed: %d %+v", code, shRes)
	}

	// Browser portal without key -> passcodeRequired=true, zero nodes, passcode NOT leaked
	pGateResp, pGateHTML := doShareHTTP(
		t, http.MethodGet, base+"/sub/lockedshare1", "9.9.9.1",
		"Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36", "text/html", nil,
	)
	if pGateResp.StatusCode != http.StatusOK {
		t.Fatalf("expected portal passcode gate 200, got %d", pGateResp.StatusCode)
	}
	gatePayload := extractPortalPayload(t, pGateHTML)
	if gatePayload["passcodeRequired"] != true || int(gatePayload["nodeCount"].(float64)) != 0 {
		t.Fatalf("expected passcodeRequired=true with 0 nodes, got %+v", gatePayload)
	}
	if strings.Contains(pGateHTML, "sec123") || strings.Contains(pGateHTML, "RemoteNode") {
		t.Fatalf("passcode or node leaked in locked portal HTML")
	}

	// Wrong key in portal -> passcodeError=true
	_, pWrongHTML := doShareHTTP(
		t, http.MethodGet, base+"/sub/lockedshare1?key=wrong", "9.9.9.1",
		"Mozilla/5.0 (Windows NT 10.0) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36", "text/html", nil,
	)
	wrongPayload := extractPortalPayload(t, pWrongHTML)
	if wrongPayload["passcodeRequired"] != true || wrongPayload["passcodeError"] != true {
		t.Fatalf("expected passcodeError=true, got %+v", wrongPayload)
	}

	// Proxy client with wrong key & failAction=notice_node -> virtual notice node, no RemoteNode
	cWrong, cWrongBody := doShareHTTP(t, http.MethodGet, base+"/sub/lockedshare1?key=bad&target=nodes", "9.9.9.2", "v2rayN/7.23", "", nil)
	if cWrong.StatusCode != http.StatusOK || cWrong.Header.Get("X-MiHub-Share-Denied") != "passcode_invalid" || strings.Contains(cWrongBody, "RemoteNode") {
		t.Fatalf("expected notice_node denial without real nodes, got status=%d hdr=%q body=%q", cWrong.StatusCode, cWrong.Header.Get("X-MiHub-Share-Denied"), cWrongBody)
	}

	// Forged ?callback_token=external MUST NOT bypass passcode!
	cForged, _ := doShareHTTP(t, http.MethodGet, base+"/sub/lockedshare1?callback_token=external&share_cb=fake", "9.9.9.2", "v2rayN/7.23", "", nil)
	if cForged.Header.Get("X-MiHub-Share-Denied") != "passcode_invalid" {
		t.Fatalf("forged callback_token bypassed passcode check! status=%d hdr=%q", cForged.StatusCode, cForged.Header.Get("X-MiHub-Share-Denied"))
	}

	// Valid key -> overrides target to clash, filename to FriendCustom.yaml, omits Subscription-Userinfo
	cOk, cOkBody := doShareHTTP(t, http.MethodGet, base+"/sub/lockedshare1?key=sec123&target=nodes", "9.9.9.3", "v2rayN/7.23", "", nil)
	if cOk.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid key, got %d", cOk.StatusCode)
	}
	if !strings.Contains(cOkBody, "proxies:") || !strings.Contains(cOkBody, "RemoteNode") {
		t.Fatalf("expected Clash YAML due to lockedTarget=clash, got:\n%s", cOkBody)
	}
	if !strings.Contains(cOk.Header.Get("Content-Disposition"), "FriendCustom.yaml") {
		t.Fatalf("expected FriendCustom.yaml Content-Disposition, got %q", cOk.Header.Get("Content-Disposition"))
	}
	if ui := cOk.Header.Get("Subscription-Userinfo"); ui != "" {
		t.Fatalf("expected hidden Subscription-Userinfo header, got %q", ui)
	}

	// Fallback ?passcode= query alias must also succeed
	cPasscodeOk, cPasscodeBody := doShareHTTP(t, http.MethodGet, base+"/sub/lockedshare1?passcode=sec123&target=nodes", "9.9.9.4", "v2rayN/7.23", "", nil)
	if cPasscodeOk.StatusCode != http.StatusOK || !strings.Contains(cPasscodeBody, "RemoteNode") {
		t.Fatalf("expected 200 with ?passcode= fallback, got status=%d body=%q", cPasscodeOk.StatusCode, cPasscodeBody)
	}

	// Brute-force lockout after 10 failed attempts on same IP
	for i := 0; i < 10; i++ {
		_, _ = doShareHTTP(t, http.MethodGet, base+"/sub/lockedshare1?key=guess", "9.9.9.99", "clash-verge/v2.0.0", "", nil)
	}
	lockedOut, _ := doShareHTTP(t, http.MethodGet, base+"/sub/lockedshare1?key=sec123", "9.9.9.99", "clash-verge/v2.0.0", "", nil)
	if lockedOut.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 brute-force lockout on 9.9.9.99, got %d", lockedOut.StatusCode)
	}

	// 2. IP window limit + clientPolicy proxy_only + allowedClients
	code, ipRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":          "IPLimit",
		"kind":           "temporary",
		"token":          "iplimit1",
		"maxUniqueIps":   2,
		"ipWindowHours":  24,
		"graceSeconds":   0,
		"clientPolicy":   "proxy_only",
		"allowedClients": []string{"clash"},
		"planId":         profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create iplimit1 failed: %d %+v", code, ipRes)
	}

	// Browser blocked by proxy_only
	bDeny, _ := doShareHTTP(t, http.MethodGet, base+"/sub/iplimit1", "8.8.8.1", "Mozilla/5.0 Chrome/124.0.0.0 Safari/537.36", "text/html", nil)
	if bDeny.StatusCode != http.StatusNotFound {
		t.Fatalf("expected browser blocked under proxy_only, got %d", bDeny.StatusCode)
	}
	// Shadowrocket blocked by allowedClients=[clash]
	srDeny, _ := doShareHTTP(t, http.MethodGet, base+"/sub/iplimit1", "8.8.8.1", "Shadowrocket/2100", "", nil)
	if srDeny.StatusCode != http.StatusNotFound {
		t.Fatalf("expected Shadowrocket blocked under allowedClients=[clash], got %d", srDeny.StatusCode)
	}
	// IP1 & IP2 succeed, IP3 blocked, IP1 revisit succeeds
	if r1, _ := doShareHTTP(t, http.MethodGet, base+"/sub/iplimit1", "8.8.8.1", "clash-verge/v2.0.0", "", nil); r1.StatusCode != http.StatusOK {
		t.Fatalf("expected IP1 200, got %d", r1.StatusCode)
	}
	if r2, _ := doShareHTTP(t, http.MethodGet, base+"/sub/iplimit1", "8.8.8.2", "clash-verge/v2.0.0", "", nil); r2.StatusCode != http.StatusOK {
		t.Fatalf("expected IP2 200, got %d", r2.StatusCode)
	}
	if r3, _ := doShareHTTP(t, http.MethodGet, base+"/sub/iplimit1", "8.8.8.3", "clash-verge/v2.0.0", "", nil); r3.StatusCode != http.StatusNotFound {
		t.Fatalf("expected IP3 404 (ip_limit), got %d", r3.StatusCode)
	}
	if r1Again, _ := doShareHTTP(t, http.MethodGet, base+"/sub/iplimit1", "8.8.8.1", "clash-verge/v2.0.0", "", nil); r1Again.StatusCode != http.StatusOK {
		t.Fatalf("expected IP1 revisit 200, got %d", r1Again.StatusCode)
	}

	// 3. Exclave permitted by allowedClients for both v2ray and singbox shares
	code, exV2Res := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":          "ExclaveV2",
		"kind":           "temporary",
		"token":          "exclavev2",
		"allowedClients": []string{"v2ray"},
		"planId":         profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create exclavev2 failed: %d %+v", code, exV2Res)
	}
	if exResp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/exclavev2", "8.8.8.4", "Exclave/0.17.80", "", nil); exResp.StatusCode != http.StatusOK {
		t.Fatalf("expected Exclave allowed under allowedClients=[v2ray], got %d", exResp.StatusCode)
	}

	code, exSbRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":          "ExclaveSB",
		"kind":           "temporary",
		"token":          "exclavesb",
		"allowedClients": []string{"singbox"},
		"planId":         profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create exclavesb failed: %d %+v", code, exSbRes)
	}
	if exResp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/exclavesb", "8.8.8.5", "Exclave/0.17.80", "", nil); exResp.StatusCode != http.StatusOK {
		t.Fatalf("expected Exclave allowed under allowedClients=[singbox], got %d", exResp.StatusCode)
	}
}

func TestProfileShareCascadeDeleteAndBackupRoundtrip(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	_, profID := seedShareTestProfile(t, base, false, "")
	code, shRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":  "PreserveMe",
		"kind":   "temporary",
		"token":  "backuptok1",
		"planId": profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, shRes)
	}
	backupUserID := shRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)

	// Export backup JSON via /api/backup/export
	code, exportRes := doAdminJSON(t, base, http.MethodPost, "/api/backup/export", map[string]any{
		"scope": "dataOnly",
	})
	if code != http.StatusOK {
		t.Fatalf("export backup failed: %d %+v", code, exportRes)
	}
	exportData, _ := exportRes["exportData"].(map[string]any)
	if exportData == nil {
		exportData = exportRes
	}
	rawBackup, _ := json.Marshal(exportData)
	if !bytes.Contains(rawBackup, []byte("backuptok1")) {
		t.Fatalf("expected backuptok1 inside exported backup JSON, got: %s", string(rawBackup))
	}

	// Delete user -> subscription stops serving immediately
	code, _ = doAdminJSON(t, base, http.MethodDelete, "/api/members/"+backupUserID, nil)
	if code != http.StatusOK {
		t.Fatalf("delete user failed: %d", code)
	}
	afterDel, _ := doShareHTTP(t, http.MethodGet, base+"/sub/backuptok1?target=nodes", "1.2.3.4", "clash-verge/v2.0.0", "", nil)
	if afterDel.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after user delete, got %d", afterDel.StatusCode)
	}

	// Restore backup -> user & plan binding & subscription restored and serve again
	var restorePayload map[string]any
	_ = json.Unmarshal(rawBackup, &restorePayload)
	code, restoreRes := doAdminJSON(t, base, http.MethodPost, "/api/backup/restore", map[string]any{
		"payload": restorePayload,
		"scope":   "dataOnly",
	})
	if code != http.StatusOK {
		t.Fatalf("restore backup failed: %d %+v", code, restoreRes)
	}
	afterRestore, bodyRestore := doShareHTTP(t, http.MethodGet, base+"/sub/backuptok1?target=nodes", "1.2.3.4", "clash-verge/v2.0.0", "", nil)
	if afterRestore.StatusCode != http.StatusOK || !strings.Contains(bodyRestore, "ShareTestNode") {
		t.Fatalf("expected restored subscription 200 with node, got %d %q", afterRestore.StatusCode, bodyRestore)
	}
}

func TestProfileShareCooldownCacheIsolationGraceAndParams(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken":        "sub",
		"subFetchMinInterval": 10,
		"fetchLimitMode":      "cache",
	})
	if code != http.StatusOK {
		t.Fatalf("patch settings failed: %d", code)
	}

	code, n1Res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "US-VLESS",
		"url":  "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls&type=tcp#US-VLESS",
	})
	if code != http.StatusCreated {
		t.Fatalf("create vless node failed: %d %+v", code, n1Res)
	}
	n1ID := n1Res["data"].(map[string]any)["id"].(string)

	code, n2Res := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "KR-Snell",
		"url":  "snell://snell-psk-secret@kr-snell.example.com:443?version=4#KR-Snell",
	})
	if code != http.StatusCreated {
		t.Fatalf("create snell node failed: %d %+v", code, n2Res)
	}
	n2ID := n2Res["data"].(map[string]any)["id"].(string)

	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":             "OwnerName",
		"manualNodes":      []string{n1ID, n2ID},
		"fetchMinInterval": 10,
		"fetchLimitMode":   "cache",
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	// 1. Public user vs unlimited hideTrafficInfo temporary user must not collide in cooldown cache
	code, ownerUserRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":           "CacheMainOwner",
		"kind":            "public",
		"token":           "cachemain",
		"hideTrafficInfo": false,
		"planId":          profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create cachemain user failed: %d %+v", code, ownerUserRes)
	}

	code, shHideRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":           "ShareSecretUser",
		"kind":            "temporary",
		"token":           "shhide1",
		"displayName":     "ShareSecretName",
		"hideTrafficInfo": true,
		"lockedTarget":    "clash",
		"planId":          profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create shhide1 failed: %d %+v", code, shHideRes)
	}

	ownerResp, ownerBody := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=clash", "198.51.100.10", "mihomo/1.19.0", "", nil)
	if ownerResp.StatusCode != http.StatusOK || !strings.Contains(ownerBody, "proxies:") {
		t.Fatalf("owner clash fetch failed: %d", ownerResp.StatusCode)
	}
	shareResp, shareBody := doShareHTTP(t, http.MethodGet, base+"/sub/shhide1", "198.51.100.10", "mihomo/1.19.0", "", nil)
	if shareResp.StatusCode != http.StatusOK {
		t.Fatalf("share fetch failed: %d", shareResp.StatusCode)
	}
	if !strings.Contains(shareResp.Header.Get("Content-Disposition"), "ShareSecretName") {
		t.Fatalf("expected share displayName in Content-Disposition, got %q", shareResp.Header.Get("Content-Disposition"))
	}
	if strings.Contains(shareBody, "cachemain") {
		t.Fatalf("share response leaked owner linkId cachemain: %s", shareBody)
	}

	// 2. UA variants (Stash vs Mihomo; sing-box 1.12 vs 1.14) must not pollute each other's cooldown cache
	stashResp, stashBody := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=clash&case=ua", "198.51.100.20", "Stash/2.6.0", "", nil)
	if stashResp.StatusCode != http.StatusOK || !strings.HasPrefix(stashBody, "#SUBSCRIBED") {
		t.Fatalf("expected Stash output to start with #SUBSCRIBED, got status=%d", stashResp.StatusCode)
	}
	metaResp1, metaBody1 := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=clash&case=ua", "198.51.100.20", "mihomo/1.19.0", "", nil)
	if metaResp1.StatusCode != http.StatusOK || metaResp1.Header.Get("X-Cache-Status") != "MISS" || metaResp1.Header.Get("X-MiHub-Rate-Limit") != "" || strings.HasPrefix(metaBody1, "#SUBSCRIBED") {
		t.Fatalf("expected Mihomo to miss Stash cache without #SUBSCRIBED prefix, got cache=%q rate=%q prefix=%v", metaResp1.Header.Get("X-Cache-Status"), metaResp1.Header.Get("X-MiHub-Rate-Limit"), strings.HasPrefix(metaBody1, "#SUBSCRIBED"))
	}
	metaResp2, _ := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=clash&case=ua", "198.51.100.20", "mihomo/1.19.0", "", nil)
	if metaResp2.StatusCode != http.StatusOK || metaResp2.Header.Get("X-Cache-Status") != "HIT" || metaResp2.Header.Get("X-MiHub-Rate-Limit") != "cache" {
		t.Fatalf("expected second Mihomo request to hit its own UA cache, got cache=%q rate=%q", metaResp2.Header.Get("X-Cache-Status"), metaResp2.Header.Get("X-MiHub-Rate-Limit"))
	}

	sb12Resp, sb12Body := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=singbox", "198.51.100.21", "sing-box/1.12.0", "", nil)
	if sb12Resp.StatusCode != http.StatusOK || strings.Contains(sb12Body, `"snell"`) {
		t.Fatalf("expected sing-box 1.12 to omit snell, got status=%d hasSnell=%v", sb12Resp.StatusCode, strings.Contains(sb12Body, `"snell"`))
	}
	sb14Resp, sb14Body := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=singbox", "198.51.100.21", "sing-box/1.14.0", "", nil)
	if sb14Resp.StatusCode != http.StatusOK || sb14Resp.Header.Get("X-Cache-Status") != "MISS" || sb14Resp.Header.Get("X-MiHub-Rate-Limit") != "" || !strings.Contains(sb14Body, `"snell"`) {
		t.Fatalf("expected sing-box 1.14 to miss 1.12 cache and include snell, got status=%d cache=%q rate=%q", sb14Resp.StatusCode, sb14Resp.Header.Get("X-Cache-Status"), sb14Resp.Header.Get("X-MiHub-Rate-Limit"))
	}
	sb14Resp2, _ := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=singbox", "198.51.100.21", "sing-box/1.14.0", "", nil)
	if sb14Resp2.StatusCode != http.StatusOK || sb14Resp2.Header.Get("X-Cache-Status") != "HIT" || sb14Resp2.Header.Get("X-MiHub-Rate-Limit") != "cache" {
		t.Fatalf("expected second sing-box 1.14 request to hit its own UA cache, got cache=%q rate=%q", sb14Resp2.Header.Get("X-Cache-Status"), sb14Resp2.Header.Get("X-MiHub-Rate-Limit"))
	}

	// 3. Unlimited-use temporary user with maxUniqueIps=1 must enforce IP limit even when subFetchMinInterval > 0
	code, shIpRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":         "ShipUser1",
		"kind":          "temporary",
		"token":         "ship1",
		"maxUniqueIps":  1,
		"ipWindowHours": 24,
		"planId":        profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create ship1 failed: %d %+v", code, shIpRes)
	}
	for i := 0; i < 2; i++ {
		resp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/ship1?target=nodes", "10.0.0.1", "mihomo/1.19.0", "", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected IP1 fetch %d to succeed, got %d", i+1, resp.StatusCode)
		}
	}
	ip2Resp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/ship1?target=nodes", "10.0.0.2", "mihomo/1.19.0", "", nil)
	if ip2Resp.StatusCode == http.StatusOK {
		t.Fatalf("expected IP2 to be blocked by maxUniqueIps=1 even under cooldown")
	}

	// 4. after_first_use unlimited-use temporary user activates firstUsedAt on first fetch under cooldown
	code, shAfuRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":             "ShAfu1",
		"kind":              "temporary",
		"token":             "shafu1",
		"expireMode":        "after_first_use",
		"expireDurationSec": 3600,
		"planId":            profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create shafu1 failed: %d %+v", code, shAfuRes)
	}
	shAfuID := shAfuRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)
	afuResp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/shafu1?target=nodes", "10.0.0.5", "mihomo/1.19.0", "", nil)
	if afuResp.StatusCode != http.StatusOK {
		t.Fatalf("expected after_first_use fetch 200, got %d", afuResp.StatusCode)
	}
	code, listSharesRes := doAdminJSON(t, base, http.MethodGet, "/api/members?kind=temporary", nil)
	if code != http.StatusOK {
		t.Fatalf("list temporary users failed: %d", code)
	}
	var afuActivated bool
	for _, rawItem := range listSharesRes["data"].([]any) {
		it := rawItem.(map[string]any)
		mem := it["member"].(map[string]any)
		sub := it["subscription"].(map[string]any)
		if mem["id"] == shAfuID {
			if fu, ok := sub["firstUsedAt"].(float64); ok && fu > 0 {
				afuActivated = true
			}
		}
	}
	if !afuActivated {
		t.Fatalf("expected after_first_use user firstUsedAt activated despite active cooldown")
	}

	// 5. Patching a user invalidates its share_grace cache immediately
	code, shGraceRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":        "ShGrace1",
		"kind":         "temporary",
		"token":        "shgrace1",
		"displayName":  "BeforeGrace",
		"graceSeconds": 120,
		"planId":       profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create shgrace1 failed: %d %+v", code, shGraceRes)
	}
	shGraceID := shGraceRes["data"].(map[string]any)["member"].(map[string]any)["id"].(string)
	g1, _ := doShareHTTP(t, http.MethodGet, base+"/sub/shgrace1?target=clash", "10.0.0.8", "mihomo/1.19.0", "", nil)
	if g1.StatusCode != http.StatusOK || !strings.Contains(g1.Header.Get("Content-Disposition"), "BeforeGrace") {
		t.Fatalf("expected BeforeGrace on initial fetch, got status=%d cd=%q", g1.StatusCode, g1.Header.Get("Content-Disposition"))
	}
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/members/"+shGraceID, map[string]any{
		"displayName": "AfterGrace",
	})
	if code != http.StatusOK {
		t.Fatalf("patch shgrace1 failed: %d", code)
	}
	g2, _ := doShareHTTP(t, http.MethodGet, base+"/sub/shgrace1?target=clash", "10.0.0.8", "mihomo/1.19.0", "", nil)
	if g2.StatusCode != http.StatusOK || !strings.Contains(g2.Header.Get("Content-Disposition"), "AfterGrace") {
		t.Fatalf("expected stale grace cache invalidated after patch, got status=%d cd=%q", g2.StatusCode, g2.Header.Get("Content-Disposition"))
	}

	// 6. lockedTarget=surge wires targetFormat into buildGeneratorOptions even for generic UA
	code, shSurgeRes := doAdminJSON(t, base, http.MethodPost, "/api/members", map[string]any{
		"email":        "ShSurge1",
		"kind":         "temporary",
		"token":        "shsurge1",
		"lockedTarget": "surge",
		"planId":       profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create shsurge1 failed: %d %+v", code, shSurgeRes)
	}
	surgeResp, surgeBody := doShareHTTP(t, http.MethodGet, base+"/sub/shsurge1", "10.0.0.9", "curl/8.0", "", nil)
	if surgeResp.StatusCode != http.StatusOK || !strings.HasPrefix(surgeResp.Header.Get("X-MiHub-Mode"), "builtin-surge") {
		t.Fatalf("expected lockedTarget=surge mode, got status=%d mode=%q", surgeResp.StatusCode, surgeResp.Header.Get("X-MiHub-Mode"))
	}
	if !strings.Contains(surgeBody, "[General]") || !strings.Contains(surgeBody, "[Proxy]") {
		t.Fatalf("expected surge sections in lockedTarget output, got:\n%s", surgeBody)
	}

	// 7. ?startPort=42001 sets Multi-Socks start port identically to ?start_port=
	msResp, msBody := doShareHTTP(t, http.MethodGet, base+"/sub/cachemain?target=clash&socks=1&startPort=42001", "10.0.0.10", "mihomo/1.19.0", "", nil)
	if msResp.StatusCode != http.StatusOK || !strings.Contains(msBody, "port: 42001") {
		t.Fatalf("expected ?startPort=42001 honored in Multi-Socks output, got status=%d body:\n%s", msResp.StatusCode, msBody)
	}
}
