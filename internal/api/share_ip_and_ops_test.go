package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
)

func TestStage4ShareIPsBatchAndAccessLogFilter(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	geoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"status":"success","query":"1.2.3.4","countryCode":"US","country":"United States","city":"Ashburn","as":"AS15169 Google LLC","org":"Google LLC","isp":"Google LLC"}]`))
	}))
	defer geoSrv.Close()

	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{
		Outbound:      netutil.OutboundPolicy{AllowPrivate: true},
		IPAPIEndpoint: geoSrv.URL,
	})

	code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"myToken":             "globaltok",
		"subFetchMinInterval": 0,
		"enableAccessLog":     true,
	})
	if code != http.StatusOK {
		t.Fatalf("patch settings failed: %d", code)
	}

	_, profID := seedShareTestProfile(t, base, false, "s4link")

	// Create 3 users: one temporary with 1-IP limit, one expired, one we will disable.
	st, createdRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":          "VIP-Alice",
		"kind":          "temporary",
		"maxUniqueIps":  1,
		"ipWindowHours": 24,
		"enabled":       true,
		"planId":        profID,
	})
	if st != http.StatusCreated {
		t.Fatalf("create user 1 failed: %d %+v", st, createdRes)
	}
	u1Obj := createdRes["data"].(map[string]any)["user"].(map[string]any)
	share1ID := u1Obj["id"].(string)
	share1Tok := u1Obj["token"].(string)

	st, expRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":       "Expired-Share",
		"kind":       "temporary",
		"expireMode": "fixed",
		"expiresAt":  time.Now().Add(-time.Hour).UnixMilli(),
		"enabled":    true,
		"planId":     profID,
	})
	if st != http.StatusCreated {
		t.Fatalf("create expired user failed: %d %+v", st, expRes)
	}
	user2ID := expRes["data"].(map[string]any)["user"].(map[string]any)["id"].(string)

	st, s3Res := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":    "Batch-Target",
		"kind":    "temporary",
		"enabled": true,
		"planId":  profID,
	})
	if st != http.StatusCreated {
		t.Fatalf("create user 3 failed: %d %+v", st, s3Res)
	}
	share3ID := s3Res["data"].(map[string]any)["user"].(map[string]any)["id"].(string)

	// Pull share1 from IP 1.2.3.4 to record an active IP and access log.
	resp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+share1Tok+"?target=base64", "1.2.3.4", "v2rayN/6.0", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pull share1 status=%d", resp.StatusCode)
	}

	// Wait briefly for async analytics goroutine to persist entry, then verify userId & search q filters.
	var dataID []any
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, logsByID := doAdminJSON(t, base, http.MethodGet, "/api/sub-access/records?range=all&userId="+share1ID, nil)
		if st != http.StatusOK {
			t.Fatalf("GET /api/sub-access/records?userId failed: %d", st)
		}
		pageMap, _ := logsByID["data"].(map[string]any)
		dataID, _ = pageMap["items"].([]any)
		if len(dataID) >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(dataID) != 1 {
		t.Fatalf("expected 1 event for userId %s, got %d (%+v)", share1ID, len(dataID), dataID)
	}
	st, logsBySearch := doAdminJSON(t, base, http.MethodGet, "/api/sub-access/records?range=all&q=vip-alice", nil)
	searchPage, _ := logsBySearch["data"].(map[string]any)
	searchItems, _ := searchPage["items"].([]any)
	if st != http.StatusOK || len(searchItems) != 1 {
		t.Fatalf("GET /api/sub-access/records?q=vip-alice failed: %d %+v", st, logsBySearch)
	}

	// GET recorded IPs for user1 -> expect 1.2.3.4
	st, ipsRes := doAdminJSON(t, base, http.MethodGet, "/api/sub-users/"+share1ID+"/sub-ips", nil)
	if st != http.StatusOK {
		t.Fatalf("GET sub-ips failed: %d %+v", st, ipsRes)
	}
	ipsData := ipsRes["data"].(map[string]any)["items"].([]any)
	if len(ipsData) != 1 || !strings.Contains(ipsData[0].(map[string]any)["ipKey"].(string), "1.2.3.4") {
		t.Fatalf("expected 1.2.3.4 in recorded IPs, got %+v", ipsData)
	}

	// Kick IP 1.2.3.4 -> should now be 0 IPs
	st, kickRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users/"+share1ID+"/sub-ips/kick", map[string]any{"ipKey": "1.2.3.4"})
	if st != http.StatusOK || kickRes["removed"] != true {
		t.Fatalf("kick ip failed: %d %+v", st, kickRes)
	}
	st, ipsAfter := doAdminJSON(t, base, http.MethodGet, "/api/sub-users/"+share1ID+"/sub-ips", nil)
	if st != http.StatusOK || len(ipsAfter["data"].(map[string]any)["items"].([]any)) != 0 {
		t.Fatalf("expected 0 IPs after kick, got %+v", ipsAfter)
	}

	// Disable user3 and delete expired user2 cleanly
	st, disableRes := doAdminJSON(t, base, http.MethodPatch, "/api/sub-users/"+share3ID, map[string]any{
		"enabled": false,
	})
	if st != http.StatusOK || disableRes["success"] != true {
		t.Fatalf("disable user3 failed: %d %+v", st, disableRes)
	}

	st, delRes := doAdminJSON(t, base, http.MethodDelete, "/api/sub-users/"+user2ID, nil)
	if st != http.StatusOK || delRes["success"] != true {
		t.Fatalf("delete expired user2 failed: %d %+v", st, delRes)
	}
}
