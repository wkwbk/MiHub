package ctl

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type upgradeRunner struct {
	available      map[string]bool
	activeServices map[string]bool
	smokeErr       error
	restartErr     error
	activeAfterRes bool
	calls          []fakeCall
}

func (u *upgradeRunner) record(name string, args ...string) {
	u.calls = append(u.calls, fakeCall{name: name, args: append([]string(nil), args...)})
}

func (u *upgradeRunner) Run(name string, args ...string) error {
	u.record(name, args...)
	if name == "systemctl" && len(args) >= 2 {
		switch args[0] {
		case "restart":
			svc := strings.TrimSuffix(args[len(args)-1], ".service")
			if u.restartErr != nil {
				return u.restartErr
			}
			if u.activeServices != nil {
				u.activeServices[svc] = u.activeAfterRes
			}
		case "start":
			svc := strings.TrimSuffix(args[len(args)-1], ".service")
			if u.restartErr != nil {
				return u.restartErr
			}
			if u.activeServices != nil {
				u.activeServices[svc] = u.activeAfterRes
			}
		case "is-active":
			svc := strings.TrimSuffix(args[len(args)-1], ".service")
			if u.activeServices[svc] {
				return nil
			}
			return fmt.Errorf("inactive")
		}
	}
	return nil
}

func (u *upgradeRunner) Output(name string, args ...string) (string, error) {
	u.record(name, args...)
	if len(args) == 1 && args[0] == "--version" && name != "" {
		if u.smokeErr != nil {
			return "", u.smokeErr
		}
		return "v2.0.0\n", nil
	}
	return "", nil
}

func (u *upgradeRunner) CombinedOutput(name string, args ...string) (string, error) {
	u.record(name, args...)
	return "", nil
}

func (u *upgradeRunner) RunAttached(name string, args ...string) error {
	u.record(name, args...)
	return nil
}

func (u *upgradeRunner) LookPath(file string) (string, error) {
	if u.available != nil {
		if ok, exists := u.available[file]; exists && !ok {
			return "", fmt.Errorf("not found: %s", file)
		}
	}
	return "/usr/bin/" + file, nil
}

func newUpgradeTestSetup(t *testing.T, newPayload []byte, runner *upgradeRunner) (*App, string, string) {
	t.Helper()
	sum := shaHex(newPayload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/mihub-master-linux-amd64"):
			_, _ = w.Write(newPayload)
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			fmt.Fprintf(w, "%s  mihub-master-linux-amd64\n", sum)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	tmp := t.TempDir()
	cfg := DefaultConfig()
	cfg.GitHubProxy = srv.URL
	cfg.Version = "v2.0.0"
	cfg.MasterBin = filepath.Join(tmp, "bin", "mihub-master")
	cfg.WorkerBin = filepath.Join(tmp, "bin", "mihub-worker")
	cfg.CLIBin = filepath.Join(tmp, "bin", "mihub")
	cfg.CLIDir = filepath.Join(tmp, "etc-mihub")
	cfg.SystemdDir = filepath.Join(tmp, "systemd")

	if err := os.MkdirAll(filepath.Dir(cfg.MasterBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.SystemdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldPayload := []byte("master-v1-old")
	if err := os.WriteFile(cfg.MasterBin, oldPayload, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.MasterServicePath(), []byte("[Unit]\nDescription=test\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	noColor := false
	app := NewApp(Options{
		Cfg:          cfg,
		Out:          &out,
		ErrOut:       &errOut,
		Runner:       runner,
		HTTPClient:   srv.Client(),
		GOOS:         "linux",
		GOARCH:       "amd64",
		IsRoot:       func() bool { return true },
		ColorEnabled: &noColor,
	})
	return app, cfg.MasterBin, string(oldPayload)
}

func TestCmdUpgradeSuccessSmokeRestartAndCleansBackup(t *testing.T) {
	newPayload := []byte("master-v2-good")
	runner := &upgradeRunner{
		activeServices: map[string]bool{"mihub-master": true},
		activeAfterRes: true,
	}
	app, masterBin, _ := newUpgradeTestSetup(t, newPayload, runner)

	if err := app.cmdUpgrade([]string{"master"}); err != nil {
		t.Fatalf("cmdUpgrade master failed: %v", err)
	}

	got, err := os.ReadFile(masterBin)
	if err != nil || !bytes.Equal(got, newPayload) {
		t.Fatalf("expected upgraded binary, got=%q err=%v", got, err)
	}
	if _, err := os.Stat(masterBin + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("expected .bak cleaned up on success, err=%v", err)
	}

	var sawVersion, sawRestart bool
	for _, c := range runner.calls {
		if strings.Contains(c.name, "mihub-master.stage.") && len(c.args) == 1 && c.args[0] == "--version" {
			sawVersion = true
		}
		if c.name == "systemctl" && len(c.args) == 2 && c.args[0] == "restart" && c.args[1] == "mihub-master.service" {
			sawRestart = true
		}
	}
	if !sawVersion || !sawRestart {
		t.Fatalf("expected staged --version smoke test and systemctl restart, calls=%+v", runner.calls)
	}
}

func TestCmdUpgradeAbortsOnSmokeCheckFailureWithoutRestart(t *testing.T) {
	newPayload := []byte("master-v2-bad-exec")
	runner := &upgradeRunner{
		activeServices: map[string]bool{"mihub-master": true},
		smokeErr:       fmt.Errorf("exec format error"),
	}
	app, masterBin, oldPayload := newUpgradeTestSetup(t, newPayload, runner)

	err := app.cmdUpgrade([]string{"master"})
	if err == nil || !strings.Contains(err.Error(), "自检失败") {
		t.Fatalf("expected smoke check failure error, got: %v", err)
	}

	got, err := os.ReadFile(masterBin)
	if err != nil || string(got) != oldPayload {
		t.Fatalf("expected original binary untouched after smoke failure, got=%q err=%v", got, err)
	}
	for _, c := range runner.calls {
		if c.name == "systemctl" && (c.args[0] == "restart" || c.args[0] == "start") {
			t.Fatalf("service must not restart on failed smoke check, calls=%+v", runner.calls)
		}
	}
}

func TestCmdUpgradeRollsBackOnPostRestartUnhealthy(t *testing.T) {
	newPayload := []byte("master-v2-crashloop")
	runner := &upgradeRunner{
		activeServices: map[string]bool{"mihub-master": true},
		activeAfterRes: false, // post-restart is-active returns inactive
	}
	app, masterBin, oldPayload := newUpgradeTestSetup(t, newPayload, runner)

	err := app.cmdUpgrade([]string{"master"})
	if err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("expected rollback error when service is inactive after upgrade, got: %v", err)
	}

	got, readErr := os.ReadFile(masterBin)
	if readErr != nil || string(got) != oldPayload {
		t.Fatalf("expected master binary rolled back to %q, got %q (err=%v)", oldPayload, got, readErr)
	}
	if _, statErr := os.Stat(masterBin + ".bak"); !os.IsNotExist(statErr) {
		t.Fatalf("expected .bak removed after rollback, err=%v", statErr)
	}
}
