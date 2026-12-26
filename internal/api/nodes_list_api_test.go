package api_test

import (
	"net/http"
	"testing"
)

func TestNodesListPaginationAndFilters(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. Requires admin auth
	resp, _ := doReqWithHeaders(t, http.MethodGet, base+"/api/nodes", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated GET /api/nodes, got %d", resp.StatusCode)
	}

	// GET /api/subscriptions remains disallowed
	code, _ := doAdminJSON(t, base, http.MethodGet, "/api/subscriptions", nil)
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for GET /api/subscriptions, got %d", code)
	}

	// 2. Seed manual nodes + one remote subscription (must not leak into /api/nodes)
	code, _ = doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name": "Remote Airport",
		"url":  "https://example.com/sub.yaml",
	})
	if code != http.StatusCreated {
		t.Fatalf("create subscription failed: %d", code)
	}

	code, batchRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes/batch", map[string]any{
		"items": []map[string]any{
			{
				"name": "US Node 1",
				"url":  "vless://11111111-1111-1111-1111-111111111111@1.1.1.1:443#US%201",
				"tags": []string{"Cloud", "AWS"},
			},
			{
				"name": "HK Node 2",
				"url":  "hysteria2://secret@2.2.2.2:443#HK%202",
				"tags": []string{"Cloud"},
			},
			{
				"name": "JP Node 3",
				"url":  "trojan://pass@3.3.3.3:443#JP%203",
				"tags": []string{},
			},
			{
				"name": "SG Node 4",
				"url":  "vless://22222222-2222-2222-2222-222222222222@4.4.4.4:443#SG%204",
				"tags": []string{"AWS"},
			},
			{
				"name": "DE Node 5",
				"url":  "socks5://user:pass@5.5.5.5:1080#DE%205",
				"tags": []string{"Cloud", "AWS"},
			},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("batch create nodes failed: %d %+v", code, batchRes)
	}

	// 3. Page 1 & Page 2 pagination + out-of-range page clamping
	code, page1Res := doAdminJSON(t, base, http.MethodGet, "/api/nodes?page=1&pageSize=2", nil)
	if code != http.StatusOK || page1Res["success"] != true {
		t.Fatalf("GET /api/nodes page 1 failed: %d %+v", code, page1Res)
	}
	p1 := page1Res["data"].(map[string]any)
	if int(p1["total"].(float64)) != 5 || int(p1["filteredTotal"].(float64)) != 5 || int(p1["totalPages"].(float64)) != 3 || int(p1["page"].(float64)) != 1 {
		t.Fatalf("unexpected page 1 metadata: %+v", p1)
	}
	if len(p1["items"].([]any)) != 2 {
		t.Fatalf("expected 2 items on page 1, got %d", len(p1["items"].([]any)))
	}

	code, page3Res := doAdminJSON(t, base, http.MethodGet, "/api/nodes?page=99&pageSize=2", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/nodes page 99 failed: %d", code)
	}
	p3 := page3Res["data"].(map[string]any)
	if int(p3["page"].(float64)) != 3 || len(p3["items"].([]any)) != 1 {
		t.Fatalf("expected clamped page 3 with 1 item, got %+v", p3)
	}

	// 4. pageSize=-1 returns all
	code, allRes := doAdminJSON(t, base, http.MethodGet, "/api/nodes?page=2&pageSize=-1", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/nodes pageSize=-1 failed: %d", code)
	}
	allData := allRes["data"].(map[string]any)
	if int(allData["page"].(float64)) != 1 || int(allData["totalPages"].(float64)) != 1 || len(allData["items"].([]any)) != 5 {
		t.Fatalf("unexpected pageSize=-1 response: %+v", allData)
	}

	// 5. Filtering by tags (AND intersection and __untagged__), protocol, and q
	code, tagRes := doAdminJSON(t, base, http.MethodGet, "/api/nodes?tags=Cloud,AWS", nil)
	if code != http.StatusOK {
		t.Fatalf("tags filter failed: %d", code)
	}
	tagData := tagRes["data"].(map[string]any)
	if int(tagData["filteredTotal"].(float64)) != 2 || int(tagData["total"].(float64)) != 5 {
		t.Fatalf("expected 2 matching Cloud+AWS nodes out of 5 total, got %+v", tagData)
	}

	code, untaggedRes := doAdminJSON(t, base, http.MethodGet, "/api/nodes?tags=__untagged__", nil)
	if code != http.StatusOK {
		t.Fatalf("__untagged__ filter failed: %d", code)
	}
	untaggedData := untaggedRes["data"].(map[string]any)
	if int(untaggedData["filteredTotal"].(float64)) != 1 {
		t.Fatalf("expected 1 untagged node, got %+v", untaggedData)
	}

	code, protoRes := doAdminJSON(t, base, http.MethodGet, "/api/nodes?protocol=vless&q=4.4.4.4", nil)
	if code != http.StatusOK {
		t.Fatalf("protocol+q filter failed: %d", code)
	}
	protoData := protoRes["data"].(map[string]any)
	if int(protoData["filteredTotal"].(float64)) != 1 {
		t.Fatalf("expected 1 matching vless node with 4.4.4.4, got %+v", protoData)
	}
	facets := protoData["facets"].(map[string]any)
	if len(facets["protocols"].([]any)) != 4 {
		t.Fatalf("expected 4 global protocol facets even while filtered, got %+v", facets["protocols"])
	}
}
