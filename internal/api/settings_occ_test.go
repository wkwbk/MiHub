package api_test

import (
	"net/http"
	"testing"
)

func TestSettingsOCCVersionConflictAndForceOverride(t *testing.T) {
	inst := startTestMaster(t)
	base := "http://" + inst.Addr().String()

	// 1. Initial GET returns configVersion >= 1.
	code, initial := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings expected 200, got %d (%+v)", code, initial)
	}
	v1, ok := initial["configVersion"].(float64)
	if !ok || v1 < 1 {
		t.Fatalf("expected positive configVersion in GET /api/settings, got %#v", initial["configVersion"])
	}

	// 2. Matching configVersion succeeds and increments configVersion.
	code, saved1 := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"fileName":      "MiHub-V2",
		"configVersion": int(v1),
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/settings matching version expected 200, got %d (%+v)", code, saved1)
	}
	v2, ok := saved1["configVersion"].(float64)
	if !ok || v2 != v1+1 {
		t.Fatalf("expected configVersion=%v after save, got %#v", v1+1, saved1["configVersion"])
	}

	// 3. Stale configVersion triggers 409 VERSION_CONFLICT with latest redacted state.
	code, conflict := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"fileName":      "Stale-Write",
		"configVersion": int(v1),
	})
	if code != http.StatusConflict {
		t.Fatalf("expected 409 for stale settings configVersion, got %d (%+v)", code, conflict)
	}
	if conflict["code"] != "VERSION_CONFLICT" {
		t.Fatalf("expected code=VERSION_CONFLICT, got %#v", conflict["code"])
	}
	latestData, _ := conflict["data"].(map[string]any)
	if latestData == nil || latestData["fileName"] != "MiHub-V2" {
		t.Fatalf("expected latest server settings in 409 payload, got %+v", conflict)
	}

	// 4. force=true bypasses OCC check and succeeds.
	code, forced := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"fileName":      "Forced-Write",
		"configVersion": int(v1),
		"force":         true,
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 with force=true, got %d (%+v)", code, forced)
	}
	v3, _ := forced["configVersion"].(float64)
	if v3 != v2+1 {
		t.Fatalf("expected configVersion=%v after forced save, got %#v", v2+1, forced["configVersion"])
	}
}
