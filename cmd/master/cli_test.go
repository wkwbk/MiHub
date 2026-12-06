package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/app"
	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestMasterCLISubcommands(t *testing.T) {
	dir := t.TempDir()

	// 1. info before init reports not initialized and creates no DB file.
	var out, errOut bytes.Buffer
	code := runSubcommand("info", []string{"--data-dir", dir}, &out, &errOut, nil)
	if code != 0 {
		t.Fatalf("info before init exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "not initialized") || !strings.Contains(out.String(), "Password Set     : no") {
		t.Fatalf("unexpected info output before init:\n%s", out.String())
	}

	// 2. init prints summary card once.
	out.Reset()
	errOut.Reset()
	code = runSubcommand("init", []string{"--data-dir", dir}, &out, &errOut, nil)
	if code != 0 {
		t.Fatalf("init exited %d: %s", code, errOut.String())
	}
	initOut := out.String()
	if !strings.Contains(initOut, "Admin Password") || !strings.Contains(initOut, "Panel Path") || !strings.Contains(initOut, "Login Path") || !strings.Contains(initOut, "Worker Token") {
		t.Fatalf("missing credential summary fields in init output:\n%s", initOut)
	}
	if !strings.Contains(initOut, "/login") {
		t.Fatalf("expected /<panelPath>/login in init output:\n%s", initOut)
	}

	// Extract secret values to ensure `info` never leaks them.
	var generatedWorkerToken string
	var generatedSubToken string
	for _, line := range strings.Split(initOut, "\n") {
		if strings.Contains(line, "Worker Token") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				generatedWorkerToken = strings.TrimSpace(parts[1])
			}
		}
		if strings.Contains(line, "Subscription Token") {
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				generatedSubToken = strings.TrimSpace(parts[1])
			}
		}
	}

	// 3. repeat init without --force preserves existing DB and prints skip notice.
	out.Reset()
	errOut.Reset()
	code = runSubcommand("init", []string{"--data-dir", dir}, &out, &errOut, nil)
	if code != 0 {
		t.Fatalf("repeat init exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "已初始化") || strings.Contains(out.String(), "Admin Password") {
		t.Fatalf("expected non-destructive skip message on repeat init, got:\n%s", out.String())
	}

	// 4. reset-password with interactive prompt: mismatch fails, valid pair succeeds.
	answers := []string{"first-pass-123", "mismatch-pass-123"}
	idx := 0
	mockPrompt := func(string) (string, error) {
		if idx >= len(answers) {
			return "", fmt.Errorf("unexpected extra prompt")
		}
		ans := answers[idx]
		idx++
		return ans, nil
	}
	out.Reset()
	errOut.Reset()
	if code = runSubcommand("reset-password", []string{"--data-dir", dir}, &out, &errOut, mockPrompt); code == 0 {
		t.Fatal("expected password mismatch to fail")
	}

	answers = []string{"interactive-new-pass", "interactive-new-pass"}
	idx = 0
	out.Reset()
	errOut.Reset()
	if code = runSubcommand("reset-password", []string{"--data-dir", dir}, &out, &errOut, mockPrompt); code != 0 {
		t.Fatalf("interactive reset-password exited %d: %s", code, errOut.String())
	}
	if strings.Contains(out.String(), "interactive-new-pass") {
		t.Fatalf("reset-password output must not echo plaintext password")
	}

	// reset-password via --password flag.
	out.Reset()
	errOut.Reset()
	if code = runSubcommand("reset-password", []string{"--data-dir", dir, "--password", "flag-new-pass-88"}, &out, &errOut, nil); code != 0 {
		t.Fatalf("flag reset-password exited %d: %s", code, errOut.String())
	}

	// Verify DB has updated hash and rotated secret.
	ctx := context.Background()
	database, err := db.Open(ctx, db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	svc := auth.NewService(auth.ServiceOptions{SettingsRepo: repo.NewSettingsRepo(database)})
	if ok, _ := svc.VerifyAdminPassword(ctx, "flag-new-pass-88"); !ok {
		_ = database.Close()
		t.Fatal("expected flag-new-pass-88 to verify after reset-password")
	}
	stored, _ := svc.GetStoredAuth(ctx)
	_ = database.Close()

	// 5. reset-path explicit and random.
	out.Reset()
	errOut.Reset()
	if code = runSubcommand("reset-path", []string{"--data-dir", dir, "--path", "/ops-gate"}, &out, &errOut, nil); code != 0 {
		t.Fatalf("reset-path explicit exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Panel Path       : /ops-gate") || !strings.Contains(out.String(), "Login Path       : /ops-gate/login") {
		t.Fatalf("expected /ops-gate Panel Path & Login Path in reset-path output:\n%s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code = runSubcommand("reset-path", []string{"--data-dir", dir}, &out, &errOut, nil); code != 0 {
		t.Fatalf("reset-path random exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Panel Path       : /m-") || !strings.Contains(out.String(), "/login") {
		t.Fatalf("expected /m-* Panel Path & Login Path in random reset-path output:\n%s", out.String())
	}

	// 6. disable-2fa.
	database, _ = db.Open(ctx, db.ResolvePath(dir))
	sRepo := repo.NewSettingsRepo(database)
	mainMap, _, _ := sRepo.GetMap(ctx, repo.SettingsKeyMain)
	mainMap["twoFactor"] = map[string]any{"enabled": true, "secret": "JBSWY3DPEHPK3PXP"}
	_ = sRepo.PutJSON(ctx, repo.SettingsKeyMain, mainMap)
	_ = database.Close()

	out.Reset()
	errOut.Reset()
	if code = runSubcommand("disable-2fa", []string{"--data-dir", dir}, &out, &errOut, nil); code != 0 {
		t.Fatalf("disable-2fa exited %d: %s", code, errOut.String())
	}

	// 7. info after init must show non-sensitive summary and NEVER leak hashes or secrets.
	out.Reset()
	errOut.Reset()
	if code = runSubcommand("info", []string{"--data-dir", dir}, &out, &errOut, nil); code != 0 {
		t.Fatalf("info after init exited %d: %s", code, errOut.String())
	}
	infoOut := out.String()
	if !strings.Contains(infoOut, "Password Set     : yes") || !strings.Contains(infoOut, "2FA Enabled      : no") || !strings.Contains(infoOut, "Panel Path       : /m-") || !strings.Contains(infoOut, "Login Path       : /m-") || !strings.Contains(infoOut, "/login") {
		t.Fatalf("unexpected info output:\n%s", infoOut)
	}
	for _, secret := range []string{"$argon2id$", stored.PasswordHash, stored.CookieSecret, generatedWorkerToken, generatedSubToken} {
		if secret != "" && strings.Contains(infoOut, secret) {
			t.Fatalf("info output leaked sensitive material %q:\n%s", secret, infoOut)
		}
	}

	// 8. ctl version delegates to internal/ctl without requiring root or Linux.
	out.Reset()
	errOut.Reset()
	if code := runSubcommand("ctl", []string{"version"}, &out, &errOut, nil); code != 0 {
		t.Fatalf("ctl version exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "mihub CLI v") {
		t.Fatalf("unexpected ctl version output:\n%s", out.String())
	}
}

func TestMasterCLIDisableTLSAndHealthcheck(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	database, err := db.Open(ctx, db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	sRepo := repo.NewSettingsRepo(database)
	if err := sRepo.PutJSON(ctx, repo.SettingsKeyPanelTLS, app.PanelTLSConfig{
		Enabled:  true,
		CertFile: "/certs/fullchain.pem",
		KeyFile:  "/certs/privkey.pem",
	}); err != nil {
		_ = database.Close()
		t.Fatalf("PutJSON panel_tls: %v", err)
	}
	_ = database.Close()

	var out, errOut bytes.Buffer
	if code := runSubcommand("info", []string{"--data-dir", dir}, &out, &errOut, nil); code != 0 {
		t.Fatalf("info exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Panel TLS        : enabled (/certs/fullchain.pem)") {
		t.Fatalf("expected enabled Panel TLS in info output:\n%s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := runSubcommand("disable-tls", []string{"--data-dir", dir}, &out, &errOut, nil); code != 0 {
		t.Fatalf("disable-tls exited %d: %s", code, errOut.String())
	}

	database, err = db.Open(ctx, db.ResolvePath(dir))
	if err != nil {
		t.Fatalf("db.Open after disable-tls: %v", err)
	}
	var after app.PanelTLSConfig
	_, _ = repo.NewSettingsRepo(database).GetJSON(ctx, repo.SettingsKeyPanelTLS, &after)
	_ = database.Close()
	if after.Enabled || after.CertFile != "/certs/fullchain.pem" || after.KeyFile != "/certs/privkey.pem" {
		t.Fatalf("expected disable-tls to disable TLS while preserving paths, got %+v", after)
	}

	// healthcheck against HTTP server
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer httpSrv.Close()

	httpURL, _ := url.Parse(httpSrv.URL)
	out.Reset()
	errOut.Reset()
	if code := runSubcommand("healthcheck", []string{"--listen", httpURL.Host}, &out, &errOut, nil); code != 0 {
		t.Fatalf("HTTP healthcheck failed (%d): %s", code, errOut.String())
	}

	// healthcheck against HTTPS server (including self-signed fallback)
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer tlsSrv.Close()

	tlsURL, _ := url.Parse(tlsSrv.URL)
	out.Reset()
	errOut.Reset()
	if code := runSubcommand("healthcheck", []string{"--listen", tlsURL.Host}, &out, &errOut, nil); code != 0 {
		t.Fatalf("HTTPS healthcheck failed (%d): %s", code, errOut.String())
	}

	// healthcheck against failing endpoint returns non-zero
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badSrv.Close()
	badURL, _ := url.Parse(badSrv.URL)
	out.Reset()
	errOut.Reset()
	if code := runSubcommand("healthcheck", []string{"--listen", badURL.Host}, &out, &errOut, nil); code == 0 {
		t.Fatal("expected healthcheck to exit non-zero on 503 response")
	}
}
