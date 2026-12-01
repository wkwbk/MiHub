package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/auth"
)

func startBootstrapTestApp(t *testing.T, desktopToken string) *app.MasterApp {
	t.Helper()
	instance := app.New(app.Options{
		DataDir:      t.TempDir(),
		ListenAddr:   "127.0.0.1:0",
		AuthMode:     app.AuthModeDual,
		DesktopToken: desktopToken,
		AdminToken:   "test-master-token",
		WorkerToken:  "test-worker-token",
	})
	if err := instance.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() {
		http.DefaultClient.CloseIdleConnections()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := instance.Shutdown(ctx); err != nil {
			t.Errorf("app.Shutdown: %v", err)
		}
	})
	return instance
}

func TestDesktopBootstrapValidAndInvalidRequests(t *testing.T) {
	const desktopToken = "desktop-bootstrap-secret-token"
	inst := startBootstrapTestApp(t, desktopToken)
	base := inst.BaseURL()

	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. Valid loopback request issues auth_session cookie and redirects 302 to /.
	resp, err := noRedirectClient.Get(base + "/_desktop/bootstrap?token=" + desktopToken)
	if err != nil {
		t.Fatalf("GET /_desktop/bootstrap: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 Found, got %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/" {
		t.Fatalf("expected Location '/', got %q", loc)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control no-store, got %q", cc)
	}

	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatalf("expected %s cookie to be set, got %+v", auth.CookieName, resp.Cookies())
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" {
		t.Fatalf("unexpected cookie attributes: %+v", sessionCookie)
	}

	// 2. Issued cookie authenticates /api/data and admin-protected /api/settings.
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New: %v", err)
	}
	authedClient := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	bootResp, err := authedClient.Get(base + "/_desktop/bootstrap?token=" + desktopToken)
	if err != nil {
		t.Fatalf("authed GET /_desktop/bootstrap: %v", err)
	}
	bootResp.Body.Close()
	if bootResp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 Found, got %d", bootResp.StatusCode)
	}

	dataResp, err := authedClient.Get(base + "/api/data")
	if err != nil {
		t.Fatalf("GET /api/data: %v", err)
	}
	var dataPayload map[string]any
	_ = json.NewDecoder(dataResp.Body).Decode(&dataPayload)
	dataResp.Body.Close()
	if dataResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 /api/data, got %d", dataResp.StatusCode)
	}
	if dataPayload["authenticated"] == false || dataPayload["resources"] == nil || dataPayload["profiles"] == nil || dataPayload["config"] == nil {
		t.Fatalf("expected authenticated /api/data payload, got %+v", dataPayload)
	}

	settingsResp, err := authedClient.Get(base + "/api/settings")
	if err != nil {
		t.Fatalf("GET /api/settings: %v", err)
	}
	settingsResp.Body.Close()
	if settingsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 /api/settings with bootstrap cookie, got %d", settingsResp.StatusCode)
	}

	// 3. Wrong or missing token returns 401 and sets no session cookie.
	for _, path := range []string{
		"/_desktop/bootstrap?token=wrong-token",
		"/_desktop/bootstrap",
	} {
		badResp, err := noRedirectClient.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		badResp.Body.Close()
		if badResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for %s, got %d", path, badResp.StatusCode)
		}
		if cc := badResp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
			t.Fatalf("expected Cache-Control no-store on 401, got %q", cc)
		}
		if len(badResp.Cookies()) != 0 {
			t.Fatalf("expected no cookies on 401, got %+v", badResp.Cookies())
		}
	}

	// 4. Non-GET method returns 405.
	postResp, err := noRedirectClient.Post(base+"/_desktop/bootstrap?token="+desktopToken, "application/json", nil)
	if err != nil {
		t.Fatalf("POST /_desktop/bootstrap: %v", err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 Method Not Allowed, got %d", postResp.StatusCode)
	}

	// 5. IPv6 loopback (::1) succeeds, while non-loopback RemoteAddr (even with spoofed X-Forwarded-For) returns 403.
	reqV6 := httptest.NewRequest(http.MethodGet, "/_desktop/bootstrap?token="+desktopToken, nil)
	reqV6.RemoteAddr = "[::1]:54321"
	recV6 := httptest.NewRecorder()
	inst.Router().ServeHTTP(recV6, reqV6)
	if recV6.Code != http.StatusFound {
		t.Fatalf("expected 302 for [::1] loopback, got %d", recV6.Code)
	}

	reqRemote := httptest.NewRequest(http.MethodGet, "/_desktop/bootstrap?token="+desktopToken, nil)
	reqRemote.RemoteAddr = "198.51.100.10:54321"
	reqRemote.Header.Set("X-Forwarded-For", "127.0.0.1")
	reqRemote.Header.Set("X-Real-IP", "127.0.0.1")
	recRemote := httptest.NewRecorder()
	inst.Router().ServeHTTP(recRemote, reqRemote)
	if recRemote.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback RemoteAddr, got %d", recRemote.Code)
	}
	if len(recRemote.Result().Cookies()) != 0 {
		t.Fatalf("expected no cookies on 403, got %+v", recRemote.Result().Cookies())
	}
}

func TestDesktopBootstrapDisabledWithoutToken(t *testing.T) {
	inst := startBootstrapTestApp(t, "")
	base := inst.BaseURL()

	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	for _, path := range []string{
		"/_desktop/bootstrap",
		"/_desktop/bootstrap?token=anything",
	} {
		resp, err := noRedirectClient.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 when DesktopToken is empty for %s, got %d", path, resp.StatusCode)
		}
		if len(resp.Cookies()) != 0 {
			t.Fatalf("expected no cookies when DesktopToken is empty, got %+v", resp.Cookies())
		}
	}
}
