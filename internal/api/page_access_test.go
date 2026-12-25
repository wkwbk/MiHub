package api_test

import (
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

	"github.com/wkwbk/MiHub/internal/api"
)

var appConfigScriptRE = regexp.MustCompile(`(?s)<script id="__MIHUB_APP_CONFIG__" type="application/json">(.*?)</script>`)
var publicBootstrapScriptRE = regexp.MustCompile(`(?s)<script id="__MIHUB_PUBLIC_BOOTSTRAP__" type="application/json">(.*?)</script>`)

func parseBootstrappedScriptJSONFromHTML(t *testing.T, re *regexp.Regexp, label, body string) map[string]any {
	t.Helper()
	m := re.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("missing %s script in HTML:\n%s", label, body)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(m[1]), &out); err != nil {
		t.Fatalf("invalid %s JSON %q: %v", label, m[1], err)
	}
	return out
}

func parseBootstrappedAppConfigFromHTML(t *testing.T, body string) map[string]any {
	return parseBootstrappedScriptJSONFromHTML(t, appConfigScriptRE, "__MIHUB_APP_CONFIG__", body)
}

func parseBootstrappedPublicFromHTML(t *testing.T, body string) map[string]any {
	return parseBootstrappedScriptJSONFromHTML(t, publicBootstrapScriptRE, "__MIHUB_PUBLIC_BOOTSTRAP__", body)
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

	// 1. Default /panel mode: unauthenticated /panel (and /panel/) -> 200 with injected default config.
	for _, entryPath := range []string{"/panel", "/panel/"} {
		rLogin, loginHTML := doGETRaw(t, noRedirClient, base+entryPath)
		if rLogin.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 on %s, got %d", entryPath, rLogin.StatusCode)
		}
		loginCfg := parseBootstrappedAppConfigFromHTML(t, loginHTML)
		if loginCfg["panelBasePath"] != "/panel" || loginCfg["hasCustomPanelPath"] != false {
			t.Fatalf("unexpected default __MIHUB_APP_CONFIG__ on %s: %+v", entryPath, loginCfg)
		}
		loginPubBoot := parseBootstrappedPublicFromHTML(t, loginHTML)
		if loginPubBoot["pathname"] != "/panel" || loginPubBoot["authenticated"] != false {
			t.Fatalf("unexpected login __MIHUB_PUBLIC_BOOTSTRAP__ on %s: %+v", entryPath, loginPubBoot)
		}
		loginPubCfg, _ := loginPubBoot["publicConfig"].(map[string]any)
		if loginPubCfg == nil || loginPubCfg["isLoginPath"] != true || loginPubCfg["panelBasePath"] != "/panel" {
			t.Fatalf("unexpected login publicConfig on %s: %+v", entryPath, loginPubBoot["publicConfig"])
		}
	}

	// Unauthenticated protected, legacy /login, /explore, & unknown paths -> 404 disguise.
	for _, blocked := range []string{"/panel/dashboard", "/panel/hosts", "/panel/login", "/login", "/explore", "/dashboard", "/dashboard/settings"} {
		resp, _ := doGETRaw(t, noRedirClient, base+blocked)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 disguise for unauth %s, got %d", blocked, resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("expected no-store on disguise response for %s, got %q", blocked, cc)
		}
	}

	// Authenticated /panel and /panel/ -> 302 redirect to /panel/dashboard.
	for _, entryPath := range []string{"/panel", "/panel/"} {
		resp, _ := doGETRaw(t, authClient, base+entryPath)
		if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/panel/dashboard" {
			t.Fatalf("expected 302 -> /panel/dashboard for auth %s, got %d (%q)", entryPath, resp.StatusCode, resp.Header.Get("Location"))
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("expected no-store on auth entry redirect for %s, got %q", entryPath, cc)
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

	// Even when authenticated, obsolete /dashboard paths are no longer redirected and return 404 disguise.
	for _, obsolete := range []string{"/dashboard", "/dashboard/settings"} {
		resp, _ := doGETRaw(t, authClient, base+obsolete)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for obsolete %s, got %d", obsolete, resp.StatusCode)
		}
	}

	// 2. Enable custom stealth panelBasePath: /m-secret.
	code, saveRes := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"panelBasePath": "/m-secret",
	})
	if code != http.StatusOK || saveRes["success"] != true {
		t.Fatalf("save custom panelBasePath failed: %d %+v", code, saveRes)
	}

	// Unauthenticated /m-secret and /m-secret/ allowed + inject /m-secret.
	for _, allowed := range []string{"/m-secret", "/m-secret/"} {
		resp, htmlBody := doGETRaw(t, noRedirClient, base+allowed)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for unauth %s, got %d", allowed, resp.StatusCode)
		}
		cfg := parseBootstrappedAppConfigFromHTML(t, htmlBody)
		if cfg["panelBasePath"] != "/m-secret" || cfg["hasCustomPanelPath"] != true {
			t.Fatalf("unexpected injected config on %s: %+v", allowed, cfg)
		}
		loginPubBoot := parseBootstrappedPublicFromHTML(t, htmlBody)
		if loginPubBoot["pathname"] != "/m-secret" || loginPubBoot["authenticated"] != false {
			t.Fatalf("unexpected custom login __MIHUB_PUBLIC_BOOTSTRAP__ on %s: %+v", allowed, loginPubBoot)
		}
		loginPubCfg, _ := loginPubBoot["publicConfig"].(map[string]any)
		if loginPubCfg == nil || loginPubCfg["isLoginPath"] != true || loginPubCfg["panelBasePath"] != "/m-secret" {
			t.Fatalf("unexpected custom login publicConfig on %s: %+v", allowed, loginPubBoot["publicConfig"])
		}
	}

	// Unauthenticated /m-secret/dashboard, /m-secret/settings, legacy /login, and all old/default paths -> 404 disguise.
	for _, blocked := range []string{"/m-secret/dashboard", "/m-secret/settings", "/m-secret/login", "/panel", "/panel/dashboard", "/panel/login", "/login", "/dashboard", "/dashboard/nodes"} {
		resp, _ := doGETRaw(t, noRedirClient, base+blocked)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for unauth %s under custom base path, got %d", blocked, resp.StatusCode)
		}
	}

	// Zero-leak guarantees on public route / & /api/public/config.
	for _, pubPath := range []string{"/"} {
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
		pubBoot := parseBootstrappedPublicFromHTML(t, htmlBody)
		if pubBoot["authenticated"] != false {
			t.Fatalf("expected authenticated=false in __MIHUB_PUBLIC_BOOTSTRAP__ on %s, got %+v", pubPath, pubBoot)
		}
		pubCfgBoot, _ := pubBoot["publicConfig"].(map[string]any)
		if pubCfgBoot == nil || pubCfgBoot["hasCustomPanelPath"] != true || pubCfgBoot["isLoginPath"] != false {
			t.Fatalf("unexpected publicConfig in __MIHUB_PUBLIC_BOOTSTRAP__ on %s: %+v", pubPath, pubBoot["publicConfig"])
		}
		if _, leaked := pubCfgBoot["panelBasePath"]; leaked {
			t.Fatalf("zero-leak violation: __MIHUB_PUBLIC_BOOTSTRAP__.publicConfig leaked panelBasePath: %+v", pubCfgBoot)
		}
		for _, key := range []string{"publicProfiles", "clients", "cores", "links"} {
			section, _ := pubBoot[key].(map[string]any)
			if section == nil || section["success"] != true {
				t.Fatalf("missing or unsuccessful %s in __MIHUB_PUBLIC_BOOTSTRAP__: %+v", key, pubBoot[key])
			}
		}
	}

	rPubCfg, pubCfgBody := doGETRaw(t, noRedirClient, base+"/api/public/config", [2]string{"X-MiHub-Path", "/"})
	if rPubCfg.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/public/config failed: %d", rPubCfg.StatusCode)
	}
	if strings.Contains(pubCfgBody, "m-secret") {
		t.Fatalf("zero-leak violation: /api/public/config leaked custom panelBasePath: %s", pubCfgBody)
	}
	var pubCfg map[string]any
	if err := json.Unmarshal([]byte(pubCfgBody), &pubCfg); err != nil {
		t.Fatalf("unmarshal public_config: %v", err)
	}
	if pubCfg["hasCustomPanelPath"] != true || pubCfg["isLoginPath"] != false {
		t.Fatalf("unexpected public_config flags from /: %+v", pubCfg)
	}
	if _, leaked := pubCfg["panelBasePath"]; leaked {
		t.Fatalf("unexpected panelBasePath key on /api/public/config from /: %+v", pubCfg)
	}

	for _, caller := range []string{"/m-secret", "/m-secret/"} {
		rPC, pcRaw := doGETRaw(t, noRedirClient, base+"/api/public/config", [2]string{"X-MiHub-Path", caller})
		if rPC.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/public/config (%s) failed: %d", caller, rPC.StatusCode)
		}
		var pcMap map[string]any
		_ = json.Unmarshal([]byte(pcRaw), &pcMap)
		if pcMap["hasCustomPanelPath"] != true || pcMap["isLoginPath"] != true || pcMap["panelBasePath"] != "/m-secret" {
			t.Fatalf("unexpected /api/public/config for %s: %+v", caller, pcMap)
		}
	}

	// Authenticated /m-secret and /m-secret/ -> 302 redirect to /m-secret/dashboard.
	for _, entryPath := range []string{"/m-secret", "/m-secret/"} {
		resp, _ := doGETRaw(t, authClient, base+entryPath)
		if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/m-secret/dashboard" {
			t.Fatalf("expected 302 -> /m-secret/dashboard for auth %s, got %d (%q)", entryPath, resp.StatusCode, resp.Header.Get("Location"))
		}
	}

	// Authenticated checks with custom panelBasePath.
	for _, sub := range api.PanelAdminSubRoutes {
		resp, _ := doGETRaw(t, authClient, base+"/m-secret"+sub)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 for auth /m-secret%s, got %d", sub, resp.StatusCode)
		}
	}
	for _, oldPanel := range []string{"/panel", "/panel/subscriptions"} {
		resp, _ := doGETRaw(t, authClient, base+oldPanel)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 for default %s when custom base active, got %d", oldPanel, resp.StatusCode)
		}
	}
	rAuthHome, authHomeHTML := doGETRaw(t, authClient, base+"/")
	if rAuthHome.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for auth GET /, got %d", rAuthHome.StatusCode)
	}
	authHomeCfg := parseBootstrappedAppConfigFromHTML(t, authHomeHTML)
	if authHomeCfg["panelBasePath"] != "/m-secret" || authHomeCfg["hasCustomPanelPath"] != true {
		t.Fatalf("expected authenticated GET / to inject custom panelBasePath, got %+v", authHomeCfg)
	}
	authPubBoot := parseBootstrappedPublicFromHTML(t, authHomeHTML)
	if authPubBoot["authenticated"] != true {
		t.Fatalf("expected authenticated=true in __MIHUB_PUBLIC_BOOTSTRAP__ for auth GET /, got %+v", authPubBoot)
	}
	authPubCfg, _ := authPubBoot["publicConfig"].(map[string]any)
	if authPubCfg == nil || authPubCfg["panelBasePath"] != "/m-secret" {
		t.Fatalf("expected authenticated GET / __MIHUB_PUBLIC_BOOTSTRAP__.publicConfig to include /m-secret, got %+v", authPubBoot["publicConfig"])
	}
}

func TestPanelBasePathCollisionValidation(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()

	// Verify collision between panelBasePath and profileToken (both same-request and partial PATCH).
	code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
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
