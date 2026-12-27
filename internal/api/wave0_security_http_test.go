package api_test

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/auth"
)

func TestChangePasswordRateLimit(t *testing.T) {
	inst := app.New(app.Options{
		Mode:          app.AppModeServer,
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AdminPassword: "initial-password-123",
		DisableTLS:    true,
		Logger:        log.New(io.Discard, "", 0),
	})
	if err := inst.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = inst.Shutdown(ctx)
	})

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, body := postJSONWithClient(t, client, inst.BaseURL(), "/api/login", map[string]any{
		"password": "initial-password-123",
	})
	if resp.StatusCode != http.StatusOK || body["success"] != true {
		t.Fatalf("login failed: %d %+v", resp.StatusCode, body)
	}

	for i := 0; i < auth.LoginRateLimitMaxAttempts; i++ {
		r, _ := postJSONWithClient(t, client, inst.BaseURL(), "/api/auth/password", map[string]any{
			"currentPassword": "wrong-password",
			"newPassword":     "new-password-456",
		})
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("attempt %d: expected 403, got %d", i+1, r.StatusCode)
		}
	}

	rLocked, lockedBody := postJSONWithClient(t, client, inst.BaseURL(), "/api/auth/password", map[string]any{
		"currentPassword": "initial-password-123",
		"newPassword":     "new-password-456",
	})
	if rLocked.StatusCode != http.StatusTooManyRequests || lockedBody["code"] != "LOGIN_RATE_LIMITED" {
		t.Fatalf("expected 429 LOGIN_RATE_LIMITED, got %d %+v", rLocked.StatusCode, lockedBody)
	}
}

func TestCronEndpointRateLimit(t *testing.T) {
	inst := app.New(app.Options{
		Mode:          app.AppModeServer,
		DataDir:       t.TempDir(),
		ListenAddr:    "127.0.0.1:0",
		AdminPassword: "initial-password-123",
		CronSecret:    "super-cron-secret",
		DisableTLS:    true,
		Logger:        log.New(io.Discard, "", 0),
	})
	if err := inst.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = inst.Shutdown(ctx)
	})

	for i := 0; i < 20; i++ {
		req, _ := http.NewRequest(http.MethodPost, inst.BaseURL()+"/cron/maintenance", nil)
		req.Header.Set("Authorization", "Bearer wrong-secret")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, resp.StatusCode)
		}
	}

	reqLocked, _ := http.NewRequest(http.MethodPost, inst.BaseURL()+"/cron/maintenance", nil)
	reqLocked.Header.Set("Authorization", "Bearer super-cron-secret")
	respLocked, err := http.DefaultClient.Do(reqLocked)
	if err != nil {
		t.Fatalf("locked request: %v", err)
	}
	respLocked.Body.Close()
	if respLocked.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on cron rate limit, got %d", respLocked.StatusCode)
	}
}
