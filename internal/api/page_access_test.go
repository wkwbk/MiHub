package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

var appConfigScriptRE = regexp.MustCompile(`(?s)<script id="__MIHUB_APP_CONFIG__" type="application/json">(.*?)</script>`)

func parseBootstrappedAppConfigFromHTML(t *testing.T, body string) map[string]any {
	t.Helper()
	m := appConfigScriptRE.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("missing __MIHUB_APP_CONFIG__ script in HTML:\n%s", body)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(m[1]), &out); err != nil {
		t.Fatalf("invalid __MIHUB_APP_CONFIG__ JSON %q: %v", m[1], err)
	}
	return out
}

func doGETRaw(t *testing.T, client *http.Client, urlStr string, headers ...[2]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		t.Fatalf("NewRequest GET %s: %v", urlStr, err)
	}
	for _, kv := range headers {
		req.Header.Set(kv[0], kv[1])
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", urlStr, err)
	}
	raw, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read GET %s body: %v", urlStr, err)
	}
	return resp, string(raw)
}

func TestPanelBasePathAccessControlZeroLeakAndRedirects(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	noRedirClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	jar, _ := cookiejar.New(nil)
	authClient := &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if resp, _ := postJSONWithClient(t, authClient, base, "/api/login", map[string]string{"password": "test-admin-password"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("admin cookie login failed: %d", resp.StatusCode)
	}

	// 1. Default /panel mode: unauthenticated /panel/login -> 200 with injected default config.
	rLogin, loginHTML := doGETRaw(t, noRedirClient, base+"/panel/login")
	if rLogin.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /panel/login, got %d", rLogin.StatusCode)
	}
	loginCfg := parseBootstrappedAppConfigFromHTML(t, loginHTML)
	if loginCfg["panelBasePath"] != "/panel" || loginCfg["hasCustomPanelPath"] != false {
		t.Fatalf("unexpected default __MIHUB_APP_CONFIG__: %+v", loginCfg)
	}

	// Unauthenticated protected/legacy paths -> 404 disguise.
	for _, blocked := range []string{"/panel", "/panel/agents", "/login", "/dashboard", "/dashboard/settings"} {
		resp, _ := doGETRaw(t, noRedirClient, base+blocked)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 disguise for unauth %s, got %d", blocked, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("expected no-store on disguise response for %s, got %q", blocked, cc)
		}
	}

	// Authenticated default /panel subroutes -> 200.
	for _, sub := range api.PanelAdminSubRoutes {
		p := "/panel" + sub
		resp, _ := doGETRaw(t, authClient, base+p)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for auth %s, got %d", p, resp.StatusCode)
		}
	}

	// Authenticated legacy /dashboard bookmarks -> 302 redirect to /panel/* preserving query string.
	rDashRoot, _ := doGETRaw(t, authClient, base+"/dashboard")
	if rDashRoot.StatusCode != http.StatusFound || rDashRoot.Header.Get("Location") != "/panel" || !strings.Contains(rDashRoot.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("unexpected /dashboard redirect: status=%d loc=%q cc=%q", rDashRoot.StatusCode, rDashRoot.Header.Get("Location"), rDashRoot.Header.Get("Cache-Control"))
	}
	rDashSettings, _ := doGETRaw(t, authClient, base+"/dashboard/settings?tab=service")
	if rDashSettings.StatusCode != http.StatusFound || rDashSettings.Header.Get("Location") != "/panel/settings?tab=service" {
		t.Fatalf("unexpected /dashboard/settings redirect: status=%d loc=%q", rDashSettings.StatusCode, rDashSettings.Header.Get("Location"))
	}

	// 2. Enable custom stealth panelBasePath: /m-secret.
	code, saveRes := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"panelBasePath": "/m-secret",
	})
	if code != http.StatusOK || saveRes["success"] != true {
		t.Fatalf("save custom panelBasePath failed: %d %+v", code, saveRes)
	}

	// Unauthenticated /m-secret and /m-secret/login allowed + inject /m-secret.
	for _, allowed := range []string{"/m-secret", "/m-secret/login"} {
		resp, htmlBody := doGETRaw(t, noRedirClient, base+allowed)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for unauth %s, got %d", allowed, resp.StatusCode)
		}
		cfg := parseBootstrappedAppConfigFromHTML(t, htmlBody)
		if cfg["panelBasePath"] != "/m-secret" || cfg["hasCustomPanelPath"] != true {
			t.Fatalf("unexpected injected config on %s: %+v", allowed, cfg)
		}
	}

	// Unauthenticated /m-secret/settings and all old/default paths -> 404 disguise.
	for _, blocked := range []string{"/m-secret/settings", "/panel", "/panel/login", "/login", "/dashboard", "/dashboard/nodes"} {
		resp, _ := doGETRaw(t, noRedirClient, base+blocked)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for unauth %s under custom base path, got %d", blocked, resp.StatusCode)
		}
	}

	// Zero-leak guarantees on public routes & /api/public_config.
	for _, pubPath := range []string{"/", "/explore"} {
		resp, htmlBody := doGETRaw(t, noRedirClient, base+pubPath)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 on public %s, got %d", pubPath, resp.StatusCode)
		}
		if strings.Contains(htmlBody, "m-secret") {
			t.Fatalf("zero-leak violation: unauthenticated GET %s exposed custom panelBasePath in HTML:\n%s", pubPath, htmlBody)
		}
		cfg := parseBootstrappedAppConfigFromHTML(t, htmlBody)
		if cfg["hasCustomPanelPath"] != true {
			t.Fatalf("expected hasCustomPanelPath=true on %s, got %+v", pubPath, cfg)
		}
		if _, leaked := cfg["panelBasePath"]; leaked {
			t.Fatalf("zero-leak violation: unauthenticated %s included panelBasePath in JSON: %+v", pubPath, cfg)
		}
	}

	rPubCfg, pubCfgBody := doGETRaw(t, noRedirClient, base+"/api/public_config", [2]string{"X-MiHub-Path", "/"})
	if rPubCfg.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/public_config failed: %d", rPubCfg.StatusCode)
	}
	if strings.Contains(pubCfgBody, "m-secret") {
		t.Fatalf("zero-leak violation: /api/public_config leaked custom panelBasePath: %s", pubCfgBody)
	}
	var pubCfg map[string]any
	if err := json.Unmarshal([]byte(pubCfgBody), &pubCfg); err != nil {
		t.Fatalf("unmarshal public_config: %v", err)
	}
	if pubCfg["hasCustomPanelPath"] != true || pubCfg["isLoginPath"] != false {
		t.Fatalf("unexpected public_config flags from /: %+v", pubCfg)
	}
	if _, leaked := pubCfg["panelBasePath"]; leaked {
		t.Fatalf("unexpected panelBasePath key on /api/public_config from /: %+v", pubCfg)
	}

	for _, caller := range []string{"/m-secret", "/m-secret/login"} {
		rPC, pcRaw := doGETRaw(t, noRedirClient, base+"/api/public_config", [2]string{"X-MiHub-Path", caller})
		if rPC.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/public_config (%s) failed: %d", caller, rPC.StatusCode)
		}
		var pcMap map[string]any
		_ = json.Unmarshal([]byte(pcRaw), &pcMap)
		if pcMap["hasCustomPanelPath"] != true || pcMap["isLoginPath"] != true || pcMap["panelBasePath"] != "/m-secret" {
			t.Fatalf("unexpected /api/public_config for %s: %+v", caller, pcMap)
		}
	}

	// Authenticated checks with custom panelBasePath.
	for _, sub := range api.PanelAdminSubRoutes {
		resp, _ := doGETRaw(t, authClient, base+"/m-secret"+sub)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for auth /m-secret%s, got %d", sub, resp.StatusCode)
		}
	}
	for _, oldPanel := range []string{"/panel", "/panel/nodes"} {
		resp, _ := doGETRaw(t, authClient, base+oldPanel)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for default %s when custom base active, got %d", oldPanel, resp.StatusCode)
		}
	}
	rDashCustom, _ := doGETRaw(t, authClient, base+"/dashboard/nodes?focus=1")
	if rDashCustom.StatusCode != http.StatusFound || rDashCustom.Header.Get("Location") != "/m-secret/nodes?focus=1" {
		t.Fatalf("expected /dashboard/nodes?focus=1 -> /m-secret/nodes?focus=1, got %d %q", rDashCustom.StatusCode, rDashCustom.Header.Get("Location"))
	}
	rAuthHome, authHomeHTML := doGETRaw(t, authClient, base+"/")
	if rAuthHome.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for auth GET /, got %d", rAuthHome.StatusCode)
	}
	authHomeCfg := parseBootstrappedAppConfigFromHTML(t, authHomeHTML)
	if authHomeCfg["panelBasePath"] != "/m-secret" || authHomeCfg["hasCustomPanelPath"] != true {
		t.Fatalf("expected authenticated GET / to inject custom panelBasePath, got %+v", authHomeCfg)
	}
}

func TestPanelBasePathCollisionValidationAndLegacyMigration(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	// Seed legacy customLoginPath BEFORE startup to verify automatic startup migration.
	preDB, err := db.Open(ctx, db.ResolvePath(dataDir))
	if err != nil {
		t.Fatalf("pre-seed db.Open: %v", err)
	}
	if err := repo.NewSettingsRepo(preDB).PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName":        "StartupMigrated",
		"customLoginPath": "/startup-gate",
	}); err != nil {
		_ = preDB.Close()
		t.Fatalf("pre-seed PutJSON: %v", err)
	}
	_ = preDB.Close()

	staticFS := fstest.MapFS{
		"index.html": {Data: []byte(`<!DOCTYPE html><html><head><title>MiHub</title></head><body><div id="app">SPA</div></body></html>`)},
	}
	inst := app.New(app.Options{
		DataDir:       dataDir,
		ListenAddr:    "127.0.0.1:0",
		AuthMode:      app.AuthModeDual,
		DesktopToken:  "test-desktop-token",
		WorkerToken:   "test-worker-token",
		AdminPassword: "test-admin-password",
		StaticFS:      staticFS,
	})
	if err := inst.Start(ctx); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() {
		shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = inst.Shutdown(shCtx)
	}()
	base := inst.BaseURL()

	// Verify startup migration applied cleanly.
	code, gotSet := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK || gotSet["panelBasePath"] != "/startup-gate" {
		t.Fatalf("expected startup-migrated panelBasePath=/startup-gate, got %d %+v", code, gotSet)
	}
	if _, hasOld := gotSet["customLoginPath"]; hasOld {
		t.Fatalf("expected legacy customLoginPath omitted from redacted settings, got %+v", gotSet)
	}

	// Verify collision between panelBasePath and profileToken (both same-request and partial PATCH).
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken":  "feed",
		"panelBasePath": "/feed",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for same-request collision feed vs /feed, got %d", code)
	}

	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken":  "feed",
		"panelBasePath": "/ops",
	})
	if code != http.StatusOK {
		t.Fatalf("expected 200 for non-colliding profileToken=feed panelBasePath=/ops, got %d", code)
	}
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"panelBasePath": "/feed/admin",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 when patching panelBasePath root segment colliding with existing profileToken=feed, got %d", code)
	}
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken": "ops",
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 when patching profileToken colliding with existing panelBasePath=/ops, got %d", code)
	}

	// Saving legacy customLoginPath key via API maps cleanly to panelBasePath.
	code, legacySave := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"customLoginPath": "/legacy-api-gate",
	})
	if code != http.StatusOK {
		t.Fatalf("legacy customLoginPath PATCH failed: %d %+v", code, legacySave)
	}
	savedData := legacySave["data"].(map[string]any)
	if savedData["panelBasePath"] != "/legacy-api-gate" {
		t.Fatalf("expected customLoginPath mapped to panelBasePath=/legacy-api-gate, got %+v", savedData)
	}
	if _, hasOld := savedData["customLoginPath"]; hasOld {
		t.Fatalf("expected customLoginPath stripped in save response, got %+v", savedData)
	}

	// Simulate an unmigrated DB row containing ONLY customLoginPath to verify redactSettings & partial PATCH preservation.
	liveDB, err := db.Open(ctx, db.ResolvePath(dataDir))
	if err != nil {
		t.Fatalf("re-open db: %v", err)
	}
	if err := repo.NewSettingsRepo(liveDB).PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName":        "UnmigratedDB",
		"customLoginPath": "/legacy-gate",
	}); err != nil {
		_ = liveDB.Close()
		t.Fatalf("seed unmigrated settings: %v", err)
	}
	_ = liveDB.Close()

	code, redactedUnmigrated := doAdminJSON(t, base, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK || redactedUnmigrated["panelBasePath"] != "/legacy-gate" {
		t.Fatalf("expected redactSettings to resolve unmigrated customLoginPath -> /legacy-gate, got %d %+v", code, redactedUnmigrated)
	}
	if _, hasOld := redactedUnmigrated["customLoginPath"]; hasOld {
		t.Fatalf("expected redactSettings to omit customLoginPath, got %+v", redactedUnmigrated)
	}

	// Unrelated partial PATCH must migrate and preserve /legacy-gate instead of wiping it!
	code, partialRes := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"fileName": "TestPartial",
	})
	if code != http.StatusOK {
		t.Fatalf("partial PATCH failed: %d %+v", code, partialRes)
	}
	partialData := partialRes["data"].(map[string]any)
	if partialData["fileName"] != "TestPartial" || partialData["panelBasePath"] != "/legacy-gate" {
		t.Fatalf("partial PATCH did not preserve legacy gate: %+v", partialData)
	}
	if _, hasOld := partialData["customLoginPath"]; hasOld {
		t.Fatalf("expected partial PATCH to remove customLoginPath, got %+v", partialData)
	}
}

func TestPanelAdminSubRoutesParityWithFrontend(t *testing.T) {
	tsPath := filepath.Join("..", "..", "web", "src", "utils", "panel-path.ts")
	raw, err := os.ReadFile(tsPath)
	if err != nil {
		t.Fatalf("read frontend panel-path.ts: %v", err)
	}
	blockRE := regexp.MustCompile(`(?s)PANEL_ADMIN_SUB_ROUTES\s*=\s*Object\.freeze\(\[(.*?)\]`)
	blockMatch := blockRE.FindSubmatch(raw)
	if len(blockMatch) != 2 {
		t.Fatalf("could not find PANEL_ADMIN_SUB_ROUTES in %s", tsPath)
	}
	itemRE := regexp.MustCompile(`'([^']*)'`)
	itemMatches := itemRE.FindAllStringSubmatch(string(blockMatch[1]), -1)
	frontendRoutes := make([]string, 0, len(itemMatches))
	for _, m := range itemMatches {
		frontendRoutes = append(frontendRoutes, m[1])
	}

	if !reflect.DeepEqual(api.PanelAdminSubRoutes, frontendRoutes) {
		t.Fatalf("backend/frontend admin subroutes drifted: backend=%v frontend=%v", api.PanelAdminSubRoutes, frontendRoutes)
	}
}
