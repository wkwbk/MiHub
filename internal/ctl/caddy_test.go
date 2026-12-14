package ctl

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeCall struct {
	name string
	args []string
}

type fakeRunner struct {
	available      map[string]bool
	validateErr    error
	validateOut    string
	reloadErr      error
	enableErr      error
	activeServices map[string]bool
	caddyVersion   string
	calls          []fakeCall
}

func (f *fakeRunner) record(name string, args ...string) {
	f.calls = append(f.calls, fakeCall{name: name, args: append([]string(nil), args...)})
}

func (f *fakeRunner) Run(name string, args ...string) error {
	f.record(name, args...)
	if name == "systemctl" && len(args) >= 2 {
		switch args[0] {
		case "is-active":
			svc := strings.TrimSuffix(args[len(args)-1], ".service")
			if f.activeServices[svc] {
				return nil
			}
			return fmt.Errorf("inactive")
		case "reload":
			if f.reloadErr != nil {
				return f.reloadErr
			}
			return nil
		case "enable":
			if f.enableErr != nil {
				return f.enableErr
			}
			return nil
		}
	}
	return nil
}

func (f *fakeRunner) Output(name string, args ...string) (string, error) {
	f.record(name, args...)
	if name == "caddy" && len(args) == 1 && args[0] == "version" {
		if f.caddyVersion != "" {
			return f.caddyVersion + "\n", nil
		}
		return "v2.10.0 h1:abc\n", nil
	}
	return "", nil
}

func (f *fakeRunner) CombinedOutput(name string, args ...string) (string, error) {
	f.record(name, args...)
	if name == "caddy" && len(args) >= 1 && args[0] == "validate" {
		return f.validateOut, f.validateErr
	}
	return "", nil
}

func (f *fakeRunner) RunAttached(name string, args ...string) error {
	f.record(name, args...)
	return nil
}

func (f *fakeRunner) LookPath(file string) (string, error) {
	if f.available != nil {
		if ok, exists := f.available[file]; exists && !ok {
			return "", fmt.Errorf("not found: %s", file)
		}
	}
	return "/usr/bin/" + file, nil
}

func newTestCaddyApp(t *testing.T, runner *fakeRunner) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	tmp := t.TempDir()
	cfg := DefaultConfig()
	cfg.Caddyfile = filepath.Join(tmp, "caddy", "Caddyfile")
	cfg.CaddySnippetDir = filepath.Join(tmp, "caddy", "mihub.d")
	cfg.CLIDir = filepath.Join(tmp, "etc-mihub")
	cfg.SystemdDir = filepath.Join(tmp, "systemd")
	cfg.MasterBin = filepath.Join(tmp, "bin", "mihub-master")

	var out, errOut bytes.Buffer
	noColor := false
	app := NewApp(Options{
		Cfg:          cfg,
		Out:          &out,
		ErrOut:       &errOut,
		Runner:       runner,
		GOOS:         "linux",
		GOARCH:       "amd64",
		IsRoot:       func() bool { return true },
		IsTTY:        func() bool { return false },
		ColorEnabled: &noColor,
	})
	return app, &out, &errOut
}

func TestCaddyApplyPreservesSitesAndDedupesImport(t *testing.T) {
	runner := &fakeRunner{
		available:      map[string]bool{"caddy": true, "systemctl": true},
		activeServices: map[string]bool{"caddy": true},
	}
	app, _, _ := newTestCaddyApp(t, runner)

	if err := os.MkdirAll(filepath.Dir(app.Cfg.Caddyfile), 0o755); err != nil {
		t.Fatal(err)
	}
	origSite := "other.example.com {\n    respond \"ok\"\n}\n"
	if err := os.WriteFile(app.Cfg.Caddyfile, []byte(origSite), 0o644); err != nil {
		t.Fatal(err)
	}

	block1 := "panel.example.com {\n    reverse_proxy 127.0.0.1:18080\n}"
	if err := app.ApplyCaddyManagedBlock(block1, "domain"); err != nil {
		t.Fatalf("first ApplyCaddyManagedBlock failed: %v", err)
	}
	block2 := "panel2.example.com {\n    reverse_proxy 127.0.0.1:18080\n}"
	if err := app.ApplyCaddyManagedBlock(block2, "domain"); err != nil {
		t.Fatalf("second ApplyCaddyManagedBlock failed: %v", err)
	}

	caddyRaw, err := os.ReadFile(app.Cfg.Caddyfile)
	if err != nil {
		t.Fatal(err)
	}
	caddyStr := string(caddyRaw)
	if !strings.Contains(caddyStr, "other.example.com") {
		t.Fatalf("existing site lost from Caddyfile:\n%s", caddyStr)
	}
	if count := strings.Count(caddyStr, caddyImportBegin); count != 1 {
		t.Fatalf("expected exactly 1 managed import block, got %d:\n%s", count, caddyStr)
	}
	if gotOrigin := app.ReadManagedCaddyOrigin(); gotOrigin != "https://panel2.example.com" {
		t.Fatalf("ReadManagedCaddyOrigin() = %q, want https://panel2.example.com", gotOrigin)
	}

	for _, c := range runner.calls {
		if c.name == "systemctl" && len(c.args) > 0 && c.args[0] == "restart" {
			t.Fatalf("expected reload rather than restart for active caddy service")
		}
	}
}

func TestCaddyRollbackOnValidateAndReloadFailure(t *testing.T) {
	runner := &fakeRunner{
		available:      map[string]bool{"caddy": true, "systemctl": true},
		activeServices: map[string]bool{"caddy": true},
		validateErr:    fmt.Errorf("exit 1"),
		validateOut:    "Error: unrecognized directive shortlived",
	}
	app, _, errOut := newTestCaddyApp(t, runner)

	if err := os.MkdirAll(filepath.Dir(app.Cfg.Caddyfile), 0o755); err != nil {
		t.Fatal(err)
	}
	origCaddyfile := "keep.example.com {\n    respond \"hi\"\n}\n"
	if err := os.WriteFile(app.Cfg.Caddyfile, []byte(origCaddyfile), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := app.ApplyCaddyManagedBlock("https://1.2.3.4:28443 {\n}", "ip-shortlived"); err == nil {
		t.Fatal("expected validate error")
	}
	if !strings.Contains(errOut.String(), "v2.10+") {
		t.Fatalf("expected v2.10+ hint in stderr, got:\n%s", errOut.String())
	}

	gotCaddy, _ := os.ReadFile(app.Cfg.Caddyfile)
	if string(gotCaddy) != origCaddyfile {
		t.Fatalf("Caddyfile not rolled back: got %q, want %q", string(gotCaddy), origCaddyfile)
	}
	if _, err := os.Stat(app.Cfg.CaddySnippetFile()); !os.IsNotExist(err) {
		t.Fatalf("expected new snippet file to be removed on rollback")
	}
	if _, err := os.Stat(app.Cfg.CaddySnippetDirResolved()); !os.IsNotExist(err) {
		t.Fatalf("expected newly created snippet dir to be removed on rollback")
	}

	// Now test reload failure rollback when an existing snippet was present.
	runner.validateErr = nil
	runner.validateOut = ""
	if err := app.ApplyCaddyManagedBlock("old.example.com {\n    reverse_proxy 127.0.0.1:18080\n}", "domain"); err != nil {
		t.Fatalf("setup ApplyCaddyManagedBlock failed: %v", err)
	}
	prevSnippet, _ := os.ReadFile(app.Cfg.CaddySnippetFile())
	prevCaddyfile, _ := os.ReadFile(app.Cfg.Caddyfile)

	runner.reloadErr = fmt.Errorf("reload failed")
	if err := app.ApplyCaddyManagedBlock("broken.example.com {\n    reverse_proxy 127.0.0.1:18080\n}", "domain"); err == nil {
		t.Fatal("expected reload error")
	}
	afterSnippet, _ := os.ReadFile(app.Cfg.CaddySnippetFile())
	afterCaddyfile, _ := os.ReadFile(app.Cfg.Caddyfile)
	if string(afterSnippet) != string(prevSnippet) || string(afterCaddyfile) != string(prevCaddyfile) {
		t.Fatalf("double-file rollback failed on reload error")
	}
}

func TestCaddySafeRemovalWithAndWithoutOtherSites(t *testing.T) {
	runner := &fakeRunner{
		available:      map[string]bool{"caddy": true, "systemctl": true},
		activeServices: map[string]bool{"caddy": true},
	}
	app, out, _ := newTestCaddyApp(t, runner)

	if err := os.MkdirAll(filepath.Dir(app.Cfg.Caddyfile), 0o755); err != nil {
		t.Fatal(err)
	}
	origSite := "blog.example.com {\n    respond \"blog\"\n}\n"
	if err := os.WriteFile(app.Cfg.Caddyfile, []byte(origSite), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.ApplyCaddyManagedBlock("panel.example.com {\n    reverse_proxy 127.0.0.1:18080\n}", "domain"); err != nil {
		t.Fatal(err)
	}
	if err := app.RemoveMihubCaddyConfig(); err != nil {
		t.Fatalf("RemoveMihubCaddyConfig failed: %v", err)
	}
	got, _ := os.ReadFile(app.Cfg.Caddyfile)
	if string(got) != origSite {
		t.Fatalf("expected original site preserved, got %q", string(got))
	}
	if _, err := os.Stat(app.Cfg.CaddySnippetFile()); !os.IsNotExist(err) {
		t.Fatal("expected mihub.caddy removed")
	}
	if _, err := os.Stat(app.Cfg.CaddySnippetDirResolved()); !os.IsNotExist(err) {
		t.Fatal("expected empty snippet dir removed")
	}

	// Empty Caddyfile case: no other sites.
	out.Reset()
	_ = os.Remove(app.Cfg.Caddyfile)
	if err := app.ApplyCaddyManagedBlock("panel.example.com {\n    reverse_proxy 127.0.0.1:18080\n}", "domain"); err != nil {
		t.Fatal(err)
	}
	if err := app.RemoveMihubCaddyConfig(); err != nil {
		t.Fatalf("RemoveMihubCaddyConfig empty failed: %v", err)
	}
	if !strings.Contains(out.String(), "不会自动停用或卸载共享的 caddy 软件包") {
		t.Fatalf("expected shared caddy preservation notice, got:\n%s", out.String())
	}
}

func TestCaddyVersionSupportsShortlived(t *testing.T) {
	cases := []struct {
		ver  string
		want int
	}{
		{"v2.10.0", 0},
		{"v2.11.2", 0},
		{"3.0.0", 0},
		{"v2.9.1", 1},
		{"v2.8.4", 1},
		{"devel", 2},
		{"", 2},
	}
	for _, tc := range cases {
		if got := CaddyVersionSupportsShortlived(tc.ver); got != tc.want {
			t.Fatalf("CaddyVersionSupportsShortlived(%q) = %d, want %d", tc.ver, got, tc.want)
		}
	}
}

func TestConfigureCaddyCustomCertRejectsInjectionHostWithColon(t *testing.T) {
	tmp := t.TempDir()
	certFile := filepath.Join(tmp, "cert.pem")
	keyFile := filepath.Join(tmp, "key.pem")
	if err := os.WriteFile(certFile, []byte("CERT"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, []byte("KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{}
	err := app.ConfigureCaddyCustomCert("evil:host\n{\n  respond 200\n}", "443", certFile, keyFile, "127.0.0.1:18080", "/panel")
	if err == nil {
		t.Fatal("expected Caddyfile injection host containing ':' and newline to be rejected")
	}
}
