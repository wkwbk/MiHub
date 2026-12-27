package workerinstall

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPathsAndEnvHelpers(t *testing.T) {
	p := LoadPaths(func(k string) (string, bool) {
		if k == "MIHUB_WORKER_BIN" {
			return " /opt/worker ", true
		}
		return "", false
	})
	if p.WorkerBin != "/opt/worker" || p.WorkerEtcDir != "/etc/mihub-worker" {
		t.Fatalf("unexpected LoadPaths: %+v", p)
	}

	tmp := t.TempDir()
	etcDir := filepath.Join(tmp, "etc")
	envText := RenderWorkerEnv(EnvSpec{
		MasterURL:   "https://panel.example.com",
		Token:       "tok-1",
		Mode:        "pull",
		WorkerID:    "wk-1",
		WorkerName:  "JP-1",
		Region:      "JP",
		PublicHost:  "1.2.3.4",
		TLSInsecure: true,
		DryRun:      true,
		Paths:       Paths{WorkerEtcDir: etcDir},
	})
	for _, want := range []string{
		"MIHUB_WORKER_WS_PATH=/ws",
		"MIHUB_TLS_INSECURE=true",
		"MIHUB_XRAY_BIN=/usr/local/bin/xray",
		"MIHUB_CERTS_DIR=" + etcDir + "/certs",
	} {
		if !strings.Contains(envText, want) {
			t.Fatalf("missing %q in env:\n%s", want, envText)
		}
	}

	if err := WriteWorkerEnvAtomic(etcDir, envText); err != nil {
		t.Fatalf("WriteWorkerEnvAtomic: %v", err)
	}
	envPath := filepath.Join(etcDir, "worker.env")
	if runtime.GOOS == "linux" {
		info, err := os.Stat(envPath)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("expected perm 0600, got %v (%v)", info.Mode().Perm(), err)
		}
	}
	if got := ReadEnvValue(envPath, "MIHUB_WORKER_TOKEN"); got != "tok-1" {
		t.Fatalf("ReadEnvValue = %q", got)
	}
	if got := ReadEnvValueTrimmed(envPath, "MIHUB_WORKER_DRY_RUN"); got != "true" {
		t.Fatalf("ReadEnvValueTrimmed = %q", got)
	}
}

func TestSystemdIDPurgeAndCLIHelpers(t *testing.T) {
	if !PathUnderHomeDir("/root/certs/a.pem") || !PathUnderHomeDir("/home/u/k.pem") || PathUnderHomeDir("/etc/mihub-worker/certs/a.pem") {
		t.Fatal("PathUnderHomeDir classification mismatch")
	}
	if !strings.Contains(RenderWorkerServiceUnit("/etc/mihub-worker", "/usr/local/bin/mihub-worker", false), "ProtectHome=true") {
		t.Fatal("expected ProtectHome=true")
	}
	unitRO := RenderWorkerServiceUnit("/etc/mihub-worker", "/usr/local/bin/mihub-worker", true)
	for _, want := range []string{
		"ProtectHome=read-only",
		"TimeoutStopSec=15s",
		"NoNewPrivileges=true",
		"ProtectSystem=full",
		"ReadWritePaths=-/etc/mihub-worker -/usr/local/bin -/usr/local/share/xray",
		"ProtectKernelTunables=true",
		"ProtectKernelModules=true",
		"ProtectControlGroups=true",
		"ProtectClock=true",
		"ProtectKernelLogs=true",
		"ProtectHostname=true",
		"RestrictNamespaces=true",
		"LockPersonality=true",
		"CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_BIND_SERVICE CAP_NET_RAW CAP_DAC_OVERRIDE CAP_FOWNER CAP_CHOWN CAP_KILL",
	} {
		if !strings.Contains(unitRO, want) {
			t.Fatalf("expected %q in worker unit:\n%s", want, unitRO)
		}
	}
	for _, forbidden := range []string{"Environment=GOGC=", "Environment=GOMEMLIMIT="} {
		if strings.Contains(unitRO, forbidden) {
			t.Fatalf("did not expect %q in worker unit:\n%s", forbidden, unitRO)
		}
	}

	// MergePreservedWorkerEnv preserves allowlisted tuning vars across reinstall without duplicating existing keys.
	mergeDir := t.TempDir()
	existingEnvPath := filepath.Join(mergeDir, "worker.env")
	existingEnv := strings.Join([]string{
		"# comment",
		"MIHUB_WORKER_TOKEN=old-token",
		"GOMEMLIMIT=64MiB",
		"MIHUB_STATS_INTERVAL=30s",
		"# MIHUB_PPROF_LISTEN=127.0.0.1:6061",
		"UNRELATED_CUSTOM=ignored",
		"",
	}, "\n")
	if err := os.WriteFile(existingEnvPath, []byte(existingEnv), 0o600); err != nil {
		t.Fatalf("write existing worker.env: %v", err)
	}
	rendered := "MIHUB_WORKER_TOKEN=new-token\nMIHUB_STATS_INTERVAL=15s\n"
	merged := MergePreservedWorkerEnv(existingEnvPath, rendered)
	if !strings.Contains(merged, "GOMEMLIMIT=64MiB") {
		t.Fatalf("expected GOMEMLIMIT preserved, got:\n%s", merged)
	}
	if strings.Count(merged, "MIHUB_STATS_INTERVAL=") != 1 || !strings.Contains(merged, "MIHUB_STATS_INTERVAL=15s") {
		t.Fatalf("expected existing rendered MIHUB_STATS_INTERVAL not duplicated or overwritten, got:\n%s", merged)
	}
	if strings.Contains(merged, "UNRELATED_CUSTOM") || strings.Contains(merged, "MIHUB_PPROF_LISTEN") || strings.Contains(merged, "old-token") {
		t.Fatalf("unexpected non-allowlisted or commented key merged:\n%s", merged)
	}

	id1 := BuildDefaultWorkerIDWithMachineID("Tokyo Node #1!", "h1", "1.2.3.4", "m1")
	id2 := BuildDefaultWorkerIDWithMachineID("Tokyo Node #1!", "h1", "1.2.3.4", "m2")
	if id1 == id2 || !strings.HasPrefix(id1, "worker-tokyo-node-1-") {
		t.Fatalf("unexpected IDs: %q vs %q", id1, id2)
	}
	if slug := SanitizeIDSlug(strings.Repeat("ab-", 20)); len(slug) > 24 {
		t.Fatalf("slug exceeds 24 bytes: %q (%d)", slug, len(slug))
	}

	for _, bad := range []string{
		"",
		"relative",
		"/",
		"/etc",
		"/etc/..",
		`/etc\..\Windows`,
		"/var/lib",
		"/usr/local/bin",
		`C:\`,
		`C:\Windows`,
		`c:\windows\`,
		`C:\Users`,
		`C:\Program Files`,
		`C:\Program Files (x86)`,
		`C:\ProgramData`,
	} {
		if _, err := ValidateSafePurgePath(bad, ""); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
	if got, err := ValidateSafePurgePath(`C:\mihub-worker`, ""); err != nil || !strings.HasSuffix(strings.ReplaceAll(got, `\`, "/"), ":/mihub-worker") {
		t.Fatalf(`expected C:\mihub-worker to be accepted, got %q (%v)`, got, err)
	}
	tmp := t.TempDir()
	linkToEtc := filepath.Join(tmp, "etc-link")
	if err := os.Symlink("/etc", linkToEtc); err == nil {
		if _, err := ValidateSafePurgePath(linkToEtc, "link"); err == nil {
			t.Fatal("expected symlink resolving to /etc to be rejected")
		}
	}

	g1 := filepath.Join(tmp, "a.tmp.1")
	_ = os.WriteFile(g1, []byte("x"), 0o600)
	RemoveGlob(filepath.Join(tmp, "a.tmp.*"))
	if _, err := os.Stat(g1); !os.IsNotExist(err) {
		t.Fatal("expected RemoveGlob to delete temp file")
	}

	if a, err := DetectLinuxArch("x86_64"); err != nil || a != "amd64" {
		t.Fatalf("DetectLinuxArch x86_64 = %q, %v", a, err)
	}
	if _, err := DetectLinuxArch("386"); err == nil {
		t.Fatal("expected unsupported arch error")
	}
	n, v, ok := SplitFlagArg("--master=https://x")
	if !ok || n != "--master" || v != "https://x" {
		t.Fatalf("SplitFlagArg = (%q, %q, %v)", n, v, ok)
	}
	val, next, err := ConsumeFlagValue([]string{"--token", "abc"}, 0, "", false)
	if err != nil || val != "abc" || next != 1 {
		t.Fatalf("ConsumeFlagValue = (%q, %d, %v)", val, next, err)
	}
	if _, _, err := ConsumeFlagValue([]string{"--token"}, 0, "", false); err == nil {
		t.Fatal("expected missing flag value error")
	}
}

func TestEnvAndSystemdControlCharValidationAndSanitization(t *testing.T) {
	badSpec := EnvSpec{
		MasterURL:  "https://panel.example.com",
		Token:      "tok\nLD_PRELOAD=/tmp/evil.so",
		WorkerName: "node-1\r\nExecStart=/bin/sh",
	}
	if err := ValidateEnvSpec(badSpec); err == nil {
		t.Fatal("expected ValidateEnvSpec to reject newline injection")
	}
	if err := ValidateEnvSpec(EnvSpec{MasterURL: "https://panel.example.com", Token: "safe-tok"}); err != nil {
		t.Fatalf("expected valid EnvSpec, got %v", err)
	}

	renderedEnv := RenderWorkerEnv(badSpec)
	if strings.Contains(renderedEnv, "\nLD_PRELOAD=") || strings.Contains(renderedEnv, "\nExecStart=") {
		t.Fatalf("RenderWorkerEnv failed to strip injected newlines:\n%s", renderedEnv)
	}

	renderedUnit := RenderWorkerServiceUnit("/etc/mihub-worker\nExecStartPre=/bin/evil", "/usr/local/bin/mihub-worker\r\nUser=nobody", false)
	if strings.Contains(renderedUnit, "\nExecStartPre=") || strings.Contains(renderedUnit, "\nUser=nobody") {
		t.Fatalf("RenderWorkerServiceUnit failed to strip injected directives:\n%s", renderedUnit)
	}
}
