package ctl

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseOptionsAndMutualExclusions(t *testing.T) {
	// Valid master flags (both space and = forms).
	mOpts, err := ParseMasterOptions([]string{
		"--listen=127.0.0.1:19090",
		"--data-dir", "/srv/mihub",
		"--domain", "panel.example.com",
		"--skip-caddy",
		"--repo", "owner/repo",
		"--version", "v1.2.3",
		"--github-proxy=",
	}, "/var/lib/mihub")
	if err != nil {
		t.Fatalf("ParseMasterOptions unexpected error: %v", err)
	}
	if mOpts.HTTPS.ListenAddr != "127.0.0.1:19090" || mOpts.DataDir != "/srv/mihub" || mOpts.HTTPS.Domain != "panel.example.com" || !mOpts.SkipCaddy || !mOpts.HasProxy {
		t.Fatalf("unexpected MasterOptions: %+v", mOpts)
	}

	// --public-ip without --tls-cert implies IPHTTPS.
	hOpts, err := ParseHTTPSOptions([]string{"--public-ip", "1.1.1.1", "--https-port", "28443"})
	if err != nil {
		t.Fatalf("ParseHTTPSOptions unexpected error: %v", err)
	}
	if !hOpts.IPHTTPS || hOpts.PublicIP != "1.1.1.1" || hOpts.HTTPSPort != "28443" {
		t.Fatalf("unexpected HTTPSOptions: %+v", hOpts)
	}

	// Mutual exclusion cases.
	badCases := [][]string{
		{"--domain", "a.example.com", "--ip-https"},
		{"--domain", "a.example.com", "--public-ip", "1.1.1.1"},
		{"--tls-cert", "/a.pem"},
		{"--tls-key", "/a.key"},
		{"--tls-cert", "/a.pem", "--tls-key", "/a.key", "--ip-https"},
		{"--unknown-flag"},
	}
	for _, args := range badCases {
		if _, err := ParseHTTPSOptions(args); err == nil {
			t.Fatalf("ParseHTTPSOptions(%v) expected error", args)
		}
		if _, err := ParseMasterOptions(args, "/var/lib/mihub"); err == nil {
			t.Fatalf("ParseMasterOptions(%v) expected error", args)
		}
	}

	wOpts, err := ParseWorkerOptions([]string{
		"--master", "https://panel.example.com",
		"--token", "secret",
		"--with-singbox",
		"--skip-xray",
		"--dry-run",
	}, "node-1")
	if err != nil {
		t.Fatalf("ParseWorkerOptions unexpected error: %v", err)
	}
	if !wOpts.WithSingbox || !wOpts.SkipXray || !wOpts.DryRun || wOpts.Name != "node-1" {
		t.Fatalf("unexpected WorkerOptions: %+v", wOpts)
	}

	if uOpts, err := ParseUninstallOptions([]string{"master", "--purge"}); err != nil || uOpts.Target != "master" || !uOpts.Purge {
		t.Fatalf("unexpected UninstallOptions: %+v, %v", uOpts, err)
	}
	if lOpts, err := ParseLogsOptions([]string{"worker", "-n", "120"}); err != nil || lOpts.Target != "worker" || lOpts.Lines != 120 {
		t.Fatalf("unexpected LogsOptions: %+v, %v", lOpts, err)
	}
}

func TestAppRunCrossPlatformAndHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	noColor := false
	app := NewApp(Options{
		Version:      "1.2.0",
		Out:          &out,
		ErrOut:       &errOut,
		GOOS:         "windows",
		GOARCH:       "amd64",
		IsTTY:        func() bool { return false },
		ColorEnabled: &noColor,
	})

	if code := app.Run([]string{"version"}); code != 0 || !strings.Contains(out.String(), "v1.2.0") {
		t.Fatalf("version failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := app.Run([]string{"--help"}); code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("--help failed: code=%d out=%q", code, out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := app.Run(nil); code != 1 || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("non-TTY empty args expected exit 1 with usage, got code=%d", code)
	}

	errOut.Reset()
	if code := app.Run([]string{"master"}); code != 1 || !strings.Contains(errOut.String(), "仅支持 Linux") {
		t.Fatalf("expected clear non-Linux error message, got code=%d err=%q", code, errOut.String())
	}

	for _, legacy := range []string{"self-update", "selfupdate", "update", "log", "caddy"} {
		out.Reset()
		errOut.Reset()
		if code := app.Run([]string{legacy}); code != 1 || !strings.Contains(errOut.String(), "Unknown subcommand") {
			t.Fatalf("expected legacy alias %q to be rejected, got code=%d err=%q", legacy, code, errOut.String())
		}
	}
}
