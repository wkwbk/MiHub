package ctl

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/workerinstall"
)

func TestValidateSafePurgePath(t *testing.T) {
	rejected := []string{
		"",
		"   ",
		"relative/path",
		"./data",
		"/",
		"/bin",
		"/etc",
		"/etc/",
		"/etc/..",
		"/usr/local/bin",
		"/var",
		"/var/lib",
		"/tmp",
	}
	for _, p := range rejected {
		if got, err := workerinstall.ValidateSafePurgePath(p, "测试路径"); err == nil {
			t.Fatalf("ValidateSafePurgePath(%q) succeeded with %q, expected rejection", p, got)
		}
	}

	accepted := []string{
		"/var/lib/mihub",
		"/etc/mihub-worker",
		filepath.Join(t.TempDir(), "mihub-data"),
	}
	for _, p := range accepted {
		if _, err := workerinstall.ValidateSafePurgePath(p, "测试路径"); err != nil {
			t.Fatalf("ValidateSafePurgePath(%q) unexpected error: %v", p, err)
		}
	}
}

func TestUninstallSandboxedWithPurgeAndPartialKeep(t *testing.T) {
	tmp := t.TempDir()
	runner := &fakeRunner{
		available:      map[string]bool{"caddy": true, "systemctl": true},
		activeServices: map[string]bool{"caddy": true},
	}

	makeApp := func() (*App, *bytes.Buffer, *bytes.Buffer, string) {
		sub := t.TempDir()
		cfg := DefaultConfig()
		cfg.CLIBin = filepath.Join(sub, "usr-local-bin", "mihub")
		cfg.CLIDir = filepath.Join(sub, "etc", "mihub")
		cfg.MasterBin = filepath.Join(sub, "usr-local-bin", "mihub-master")
		cfg.WorkerBin = filepath.Join(sub, "usr-local-bin", "mihub-worker")
		cfg.SystemdDir = filepath.Join(sub, "systemd")
		cfg.WorkerEtcDir = filepath.Join(sub, "etc", "mihub-worker")
		cfg.Caddyfile = filepath.Join(sub, "caddy", "Caddyfile")
		cfg.CaddySnippetDir = filepath.Join(sub, "caddy", "mihub.d")
		cfg.MasterDataDir = filepath.Join(sub, "var-lib", "mihub")

		for _, d := range []string{
			filepath.Dir(cfg.CLIBin),
			cfg.CLIDir,
			cfg.SystemdDir,
			cfg.WorkerEtcDir,
			filepath.Dir(cfg.Caddyfile),
			cfg.MasterDataDir,
		} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		// Create files representing installed master + worker + caddy + CLI wrapper.
		_ = os.WriteFile(cfg.CLIBin, []byte("#!/bin/sh\n"), 0o755)
		_ = os.WriteFile(cfg.MasterBin, []byte("master"), 0o755)
		_ = os.WriteFile(cfg.MasterBin+".new.999", []byte("tmp"), 0o755)
		_ = os.WriteFile(cfg.WorkerBin, []byte("worker"), 0o755)
		_ = os.WriteFile(cfg.MasterServicePath(), []byte(RenderMasterServiceUnit("127.0.0.1:18080", cfg.MasterDataDir, cfg.CLIDir, cfg.MasterBin)), 0o644)
		_ = os.WriteFile(cfg.WorkerServicePath(), []byte(workerinstall.RenderWorkerServiceUnit(cfg.WorkerEtcDir, cfg.WorkerBin, false)), 0o644)
		_ = os.WriteFile(filepath.Join(cfg.MasterDataDir, "mihub.db"), []byte("db"), 0o600)
		_ = os.WriteFile(filepath.Join(cfg.WorkerEtcDir, "worker.env"), []byte("env"), 0o600)
		_ = os.WriteFile(filepath.Join(cfg.CLIDir, "cli.env"), []byte("MIHUB_REPO=wkwbk/MiHub\n"), 0o644)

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
		_ = app.ApplyCaddyManagedBlock("panel.example.com {\n    reverse_proxy 127.0.0.1:18080\n}", "domain")
		out.Reset()
		errOut.Reset()
		return app, &out, &errOut, sub
	}

	_ = tmp
	// 1. Uninstall worker only: CLI & Master must stay.
	app1, out1, _, _ := makeApp()
	if err := app1.cmdUninstall([]string{"worker"}); err != nil {
		t.Fatalf("uninstall worker failed: %v", err)
	}
	if _, err := os.Stat(app1.Cfg.WorkerBin); !os.IsNotExist(err) {
		t.Fatal("expected worker binary removed")
	}
	if _, err := os.Stat(app1.Cfg.CLIBin); err != nil {
		t.Fatalf("expected CLI wrapper retained while master remains installed: %v", err)
	}
	if !strings.Contains(out1.String(), "已保留") {
		t.Fatalf("expected retention message in output:\n%s", out1.String())
	}

	// 2. Uninstall all --purge: removes services, binaries, Caddy snippet, data/config dirs, and CLI wrapper.
	app2, out2, _, _ := makeApp()
	if err := app2.cmdUninstall([]string{"all", "--purge"}); err != nil {
		t.Fatalf("uninstall all --purge failed: %v", err)
	}
	for _, gone := range []string{
		app2.Cfg.MasterBin,
		app2.Cfg.MasterBin + ".new.999",
		app2.Cfg.WorkerBin,
		app2.Cfg.MasterServicePath(),
		app2.Cfg.WorkerServicePath(),
		app2.Cfg.CaddySnippetFile(),
		app2.Cfg.MasterDataDir,
		app2.Cfg.WorkerEtcDir,
		app2.Cfg.CLIDir,
		app2.Cfg.CLIBin,
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be deleted on uninstall all --purge", gone)
		}
	}
	if !strings.Contains(out2.String(), "已自清理快捷管理命令") {
		t.Fatalf("expected self-cleanup message:\n%s", out2.String())
	}
}
