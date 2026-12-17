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

	// Create 3 shares: one active with 1-IP limit, one expired, one we will batch-disable.
	st, createdRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profID+"/shares", map[string]any{
		"remark":        "VIP-Alice",
		"maxUniqueIps":  1,
		"ipWindowHours": 24,
		"enabled":       true,
	})
	if st != http.StatusCreated {
		t.Fatalf("create share 1 failed: %d %+v", st, createdRes)
	}
	share1 := createdRes["data"].(map[string]any)
	share1ID := share1["id"].(string)
	share1Tok := share1["token"].(string)

	st, expRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profID+"/shares", map[string]any{
		"remark":     "Expired-Share",
		"expireMode": "fixed",
		"expiresAt":  time.Now().Add(-time.Hour).UnixMilli(),
		"enabled":    true,
	})
	if st != http.StatusCreated {
		t.Fatalf("create expired share failed: %d %+v", st, expRes)
	}

	st, s3Res := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profID+"/shares", map[string]any{
		"remark":  "Batch-Target",
		"enabled": true,
	})
	if st != http.StatusCreated {
		t.Fatalf("create share 3 failed: %d %+v", st, s3Res)
	}
	share3ID := s3Res["data"].(map[string]any)["id"].(string)

	// Pull share1 from IP 1.2.3.4 to record an active IP and access log.
	resp, _ := doShareHTTP(t, http.MethodGet, base+"/sub/"+share1Tok+"?target=base64", "1.2.3.4", "v2rayN/6.0", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pull share1 status=%d", resp.StatusCode)
	}

	// Wait briefly for async analytics goroutine to persist entry, then verify shareId & shareRemark filters.
	var dataID []any
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		st, logsByID := doAdminJSON(t, base, http.MethodGet, "/api/sub-access/records?range=all&shareId="+share1ID, nil)
		if st != http.StatusOK {
			t.Fatalf("GET /api/sub-access/records?shareId failed: %d", st)
		}
		pageMap, _ := logsByID["data"].(map[string]any)
		dataID, _ = pageMap["items"].([]any)
		if len(dataID) >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(dataID) != 1 {
		t.Fatalf("expected 1 event for shareId %s, got %d (%+v)", share1ID, len(dataID), dataID)
	}
	st, logsByRemark := doAdminJSON(t, base, http.MethodGet, "/api/sub-access/records?range=all&shareRemark=vip-alice", nil)
	remarkPage, _ := logsByRemark["data"].(map[string]any)
	remarkItems, _ := remarkPage["items"].([]any)
	if st != http.StatusOK || len(remarkItems) != 1 {
		t.Fatalf("GET /api/sub-access/records?shareRemark failed: %d %+v", st, logsByRemark)
	}

	// GET recorded IPs for share1 -> expect 1.2.3.4
	st, ipsRes := doAdminJSON(t, base, http.MethodGet, "/api/profiles/"+profID+"/shares/"+share1ID+"/ips", nil)
	if st != http.StatusOK {
		t.Fatalf("GET ips failed: %d %+v", st, ipsRes)
	}
	ipsData := ipsRes["data"].([]any)
	if len(ipsData) != 1 || !strings.Contains(ipsData[0].(map[string]any)["ipKey"].(string), "1.2.3.4") {
		t.Fatalf("expected 1.2.3.4 in recorded IPs, got %+v", ipsData)
	}

	// Kick IP 1.2.3.4 -> should now be 0 IPs
	st, kickRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profID+"/shares/"+share1ID+"/ips/kick", map[string]any{"ipKey": "1.2.3.4"})
	if st != http.StatusOK || kickRes["removed"] != true {
		t.Fatalf("kick ip failed: %d %+v", st, kickRes)
	}
	st, ipsAfter := doAdminJSON(t, base, http.MethodGet, "/api/profiles/"+profID+"/shares/"+share1ID+"/ips", nil)
	if st != http.StatusOK || len(ipsAfter["data"].([]any)) != 0 {
		t.Fatalf("expected 0 IPs after kick, got %+v", ipsAfter)
	}

	// Batch disable share3
	st, disableRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profID+"/shares/batch", map[string]any{
		"action": "disable",
		"ids":    []string{share3ID},
	})
	if st != http.StatusOK || int(disableRes["count"].(float64)) != 1 {
		t.Fatalf("batch disable failed: %d %+v", st, disableRes)
	}

	// Batch clean_expired removes the expired share
	st, cleanRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles/"+profID+"/shares/batch", map[string]any{
		"action": "clean_expired",
	})
	if st != http.StatusOK || int(cleanRes["count"].(float64)) != 1 {
		t.Fatalf("batch clean_expired failed: %d %+v", st, cleanRes)
	}
}
