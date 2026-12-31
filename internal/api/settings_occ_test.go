package api_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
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

	// 5. 2FA setup/enable/disable live in settings[auth] and must NOT bump settings[main].configVersion.
	code, setup2FA := doAdminJSON(t, base, http.MethodPost, "/api/auth/2fa/setup", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("2fa/setup failed: %d %+v", code, setup2FA)
	}
	if _, hasVer := setup2FA["configVersion"]; hasVer {
		t.Fatalf("expected 2fa/setup not to emit settings[main].configVersion, got %+v", setup2FA)
	}
	secret, _ := setup2FA["secret"].(string)
	totpCode, err := auth.GenerateTotpCodeAt(secret, time.Now().UnixMilli(), auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
	if err != nil {
		t.Fatalf("GenerateTotpCodeAt: %v", err)
	}
	code, en2FA := doAdminJSON(t, base, http.MethodPost, "/api/auth/2fa/enable", map[string]any{"code": totpCode})
	if code != http.StatusOK {
		t.Fatalf("2fa/enable failed: %d %+v", code, en2FA)
	}
	if _, hasVer := en2FA["configVersion"]; hasVer {
		t.Fatalf("expected 2fa/enable not to emit settings[main].configVersion, got %+v", en2FA)
	}

	freshCode, _ := auth.GenerateTotpCodeAt(secret, time.Now().UnixMilli(), auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
	code, dis2FA := doAdminJSON(t, base, http.MethodPost, "/api/auth/2fa/disable", map[string]any{
		"password": "test-admin-password",
		"code":     freshCode,
	})
	if code != http.StatusOK {
		t.Fatalf("2fa/disable failed: %d %+v", code, dis2FA)
	}
	if _, hasVer := dis2FA["configVersion"]; hasVer {
		t.Fatalf("expected 2fa/disable not to emit settings[main].configVersion, got %+v", dis2FA)
	}

	// Saving settings with v3 (from before 2FA setup/enable/disable) must still succeed without 409 conflict!
	code, savedAfter := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"fileName":      "MiHub-After-2FA",
		"configVersion": int(v3),
	})
	if code != http.StatusOK {
		t.Fatalf("expected settings save with unchanged configVersion=%v after 2fa lifecycle to succeed, got %d (%+v)", v3, code, savedAfter)
	}
}
