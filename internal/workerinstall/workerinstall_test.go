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
	if !strings.Contains(RenderWorkerServiceUnit("/etc/mihub-worker", "/usr/local/bin/mihub-worker", true), "ProtectHome=read-only") {
		t.Fatal("expected ProtectHome=read-only")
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
