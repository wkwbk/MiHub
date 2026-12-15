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

	// 5. Token rotation, 2FA setup/enable/disable all return bumped configVersion usable in subsequent settings save.
	code, rotRes := doAdminJSON(t, base, http.MethodPost, "/api/settings/rotate-token", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("rotate-token failed: %d %+v", code, rotRes)
	}
	rotData, _ := rotRes["data"].(map[string]any)
	vRot, _ := rotData["configVersion"].(float64)
	if vRot != v3+1 {
		t.Fatalf("expected configVersion=%v after rotate-token, got %#v", v3+1, rotData["configVersion"])
	}

	code, setup2FA := doAdminJSON(t, base, http.MethodPost, "/api/auth/2fa/setup", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("2fa/setup failed: %d %+v", code, setup2FA)
	}
	vSetup, _ := setup2FA["configVersion"].(float64)
	if vSetup != vRot+1 {
		t.Fatalf("expected configVersion=%v after 2fa/setup, got %#v", vRot+1, setup2FA["configVersion"])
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
	vEn, _ := en2FA["configVersion"].(float64)
	if vEn != vSetup+1 {
		t.Fatalf("expected configVersion=%v after 2fa/enable, got %#v", vSetup+1, en2FA["configVersion"])
	}

	freshCode, _ := auth.GenerateTotpCodeAt(secret, time.Now().UnixMilli(), auth.DefaultTotpStepSec, auth.DefaultTotpDigits)
	code, dis2FA := doAdminJSON(t, base, http.MethodPost, "/api/auth/2fa/disable", map[string]any{
		"password": "test-admin-password",
		"code":     freshCode,
	})
	if code != http.StatusOK {
		t.Fatalf("2fa/disable failed: %d %+v", code, dis2FA)
	}
	vDis, _ := dis2FA["configVersion"].(float64)
	if vDis != vEn+1 {
		t.Fatalf("expected configVersion=%v after 2fa/disable, got %#v", vEn+1, dis2FA["configVersion"])
	}

	code, savedAfter := doAdminJSON(t, base, http.MethodPost, "/api/settings", map[string]any{
		"fileName":      "MiHub-After-2FA",
		"configVersion": int(vDis),
	})
	if code != http.StatusOK {
		t.Fatalf("expected settings save with configVersion=%v after 2fa/disable to succeed, got %d (%+v)", vDis, code, savedAfter)
	}
}
