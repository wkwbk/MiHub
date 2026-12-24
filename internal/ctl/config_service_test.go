package ctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/workerinstall"
)

func TestConfigPersistenceAndEnvPrecedence(t *testing.T) {
	tmp := t.TempDir()
	cliDir := filepath.Join(tmp, "etc-mihub")

	env1 := map[string]string{
		"MIHUB_CLI_DIR": cliDir,
	}
	cfg := LoadConfig(func(k string) (string, bool) {
		v, ok := env1[k]
		return v, ok
	})
	cfg.Repo = "custom/repo"
	cfg.GitHubProxy = "https://mirror.example.com"
	cfg.MasterDataDir = filepath.Join(tmp, "data")
	if err := cfg.SaveCLIEnv(true); err != nil {
		t.Fatalf("SaveCLIEnv failed: %v", err)
	}

	// Reload without proxy env: picks up saved values.
	cfg2 := LoadConfig(func(k string) (string, bool) {
		v, ok := env1[k]
		return v, ok
	})
	if cfg2.Repo != "custom/repo" || cfg2.GitHubProxy != "https://mirror.example.com" || cfg2.MasterDataDir != filepath.Join(tmp, "data") {
		t.Fatalf("unexpected reloaded config: %+v", cfg2)
	}

	// Explicit empty MIHUB_GITHUB_PROXY="" overrides saved proxy.
	env2 := map[string]string{
		"MIHUB_CLI_DIR":      cliDir,
		"MIHUB_GITHUB_PROXY": "",
	}
	cfg3 := LoadConfig(func(k string) (string, bool) {
		v, ok := env2[k]
		return v, ok
	})
	if cfg3.GitHubProxy != "" {
		t.Fatalf("expected explicit empty MIHUB_GITHUB_PROXY to clear saved proxy, got %q", cfg3.GitHubProxy)
	}
}

func TestSystemdUnitRenderingAndReadback(t *testing.T) {
	tmp := t.TempDir()
	cfg := DefaultConfig()
	cfg.SystemdDir = filepath.Join(tmp, "systemd")
	cfg.CLIDir = filepath.Join(tmp, "etc-mihub")
	cfg.MasterBin = filepath.Join(tmp, "bin", "mihub-master")
	cfg.WorkerBin = filepath.Join(tmp, "bin", "mihub-worker")
	cfg.WorkerEtcDir = filepath.Join(tmp, "etc-worker")

	if err := os.MkdirAll(cfg.SystemdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	masterUnit := RenderMasterServiceUnit("127.0.0.1:28080", "/srv/mihub-data", cfg.CLIDir, cfg.MasterBin)
	if err := os.WriteFile(cfg.MasterServicePath(), []byte(masterUnit), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"User=mihub",
		"ProtectSystem=strict",
		"ReadWritePaths=/srv/mihub-data",
		"Environment=MIHUB_LISTEN=127.0.0.1:28080",
		"Environment=MIHUB_DATA_DIR=/srv/mihub-data",
	} {
		if !strings.Contains(masterUnit, want) {
			t.Fatalf("master unit missing %q:\n%s", want, masterUnit)
		}
	}

	if got := cfg.ResolveMasterListenAddr(); got != "127.0.0.1:28080" {
		t.Fatalf("ResolveMasterListenAddr() = %q, want 127.0.0.1:28080", got)
	}
	if got := cfg.ResolveMasterDataDir(); got != "/srv/mihub-data" {
		t.Fatalf("ResolveMasterDataDir() = %q, want /srv/mihub-data", got)
	}

	workerUnit := workerinstall.RenderWorkerServiceUnit(cfg.WorkerEtcDir, cfg.WorkerBin, false)
	if !strings.Contains(workerUnit, "EnvironmentFile="+cfg.WorkerEtcDir+"/worker.env") {
		t.Fatalf("worker unit missing EnvironmentFile:\n%s", workerUnit)
	}

	workerEnv := workerinstall.RenderWorkerEnv(workerinstall.EnvSpec{
		MasterURL:   "https://panel.example.com",
		Token:       "tok-123",
		Mode:        "pull",
		WorkerID:    "worker-jp-01-abcdef",
		WorkerName:  "JP-01",
		Region:      "JP",
		PublicHost:  "1.2.3.4",
		GitHubProxy: "",
		DryRun:      true,
	})
	if err := workerinstall.WriteWorkerEnvAtomic(cfg.WorkerEtcDir, workerEnv); err != nil {
		t.Fatalf("WriteWorkerEnvAtomic failed: %v", err)
	}
	if got := workerinstall.ReadEnvValue(cfg.WorkerEnvPath(), "MIHUB_WORKER_ID"); got != "worker-jp-01-abcdef" {
		t.Fatalf("ReadEnvValue(MIHUB_WORKER_ID) = %q", got)
	}
	if got := workerinstall.ReadEnvValue(cfg.WorkerEnvPath(), "MIHUB_WORKER_DRY_RUN"); got != "true" {
		t.Fatalf("ReadEnvValue(MIHUB_WORKER_DRY_RUN) = %q", got)
	}

	id1 := workerinstall.BuildDefaultWorkerIDWithMachineID("Tokyo Node 01!", "host1", "1.2.3.4", "mach-1")
	id2 := workerinstall.BuildDefaultWorkerIDWithMachineID("Tokyo Node 01!", "host1", "1.2.3.4", "mach-1")
	id3 := workerinstall.BuildDefaultWorkerIDWithMachineID("Tokyo Node 01!", "host1", "1.2.3.4", "mach-2")
	if id1 != id2 {
		t.Fatalf("expected deterministic worker ID, got %q != %q", id1, id2)
	}
	if id1 == id3 || !strings.HasPrefix(id1, "worker-tokyo-node-01-") {
		t.Fatalf("unexpected worker ID format: %q vs %q", id1, id3)
	}

	injectedMasterUnit := RenderMasterServiceUnit("127.0.0.1:28080\nUser=root", "/srv/mihub-data", cfg.CLIDir, cfg.MasterBin)
	if strings.Contains(injectedMasterUnit, "\nUser=root") {
		t.Fatalf("RenderMasterServiceUnit failed to strip injected directive:\n%s", injectedMasterUnit)
	}
}
