package ctl

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultRepo       = "wkwbk/MiHub"
	defaultVersion    = "latest"
	defaultListenAddr = "127.0.0.1:18080"
	defaultDataDir    = "/var/lib/mihub"
)

// Config holds filesystem paths and runtime settings for the MiHub operations CLI.
type Config struct {
	CLIBin          string
	CLIDir          string
	MasterBin       string
	WorkerBin       string
	SystemdDir      string
	WorkerEtcDir    string
	Caddyfile       string
	CaddySnippetDir string
	XrayBin         string
	XrayAssetDir    string
	SingboxBin      string
	DefaultDataDir  string

	Repo          string
	Version       string
	GitHubProxy   string
	MasterDataDir string
}

// DefaultConfig returns a Config populated with standard Linux production defaults.
func DefaultConfig() *Config {
	return &Config{
		CLIBin:         "/usr/local/bin/mihub",
		CLIDir:         "/etc/mihub",
		MasterBin:      "/usr/local/bin/mihub-master",
		WorkerBin:      "/usr/local/bin/mihub-worker",
		SystemdDir:     "/etc/systemd/system",
		WorkerEtcDir:   "/etc/mihub-worker",
		Caddyfile:      "/etc/caddy/Caddyfile",
		XrayBin:        "/usr/local/bin/xray",
		XrayAssetDir:   "/usr/local/share/xray",
		SingboxBin:     "/usr/local/bin/sing-box",
		DefaultDataDir: defaultDataDir,

		Repo:          defaultRepo,
		Version:       defaultVersion,
		MasterDataDir: defaultDataDir,
	}
}

// LoadConfig builds a Config from defaults, persisted cli.env, and environment overrides.
func LoadConfig(lookupEnv func(string) (string, bool)) *Config {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	cfg := DefaultConfig()

	envNonEmpty := func(key string, dst *string) {
		if v, ok := lookupEnv(key); ok && strings.TrimSpace(v) != "" {
			*dst = strings.TrimSpace(v)
		}
	}

	envNonEmpty("MIHUB_CLI_BIN", &cfg.CLIBin)
	envNonEmpty("MIHUB_CLI_DIR", &cfg.CLIDir)
	envNonEmpty("MIHUB_MASTER_BIN", &cfg.MasterBin)
	envNonEmpty("MIHUB_WORKER_BIN", &cfg.WorkerBin)
	envNonEmpty("MIHUB_SYSTEMD_DIR", &cfg.SystemdDir)
	envNonEmpty("MIHUB_WORKER_ETC_DIR", &cfg.WorkerEtcDir)
	envNonEmpty("MIHUB_CADDYFILE", &cfg.Caddyfile)
	envNonEmpty("MIHUB_CADDY_SNIPPET_DIR", &cfg.CaddySnippetDir)

	cliEnv := cfg.CLIEnvPath()
	savedRepo := strings.TrimSpace(ReadEnvValue(cliEnv, "MIHUB_REPO"))
	savedProxy := strings.TrimSpace(ReadEnvValue(cliEnv, "MIHUB_GITHUB_PROXY"))
	savedDataDir := strings.TrimSpace(ReadEnvValue(cliEnv, "MIHUB_DATA_DIR"))

	if savedRepo != "" {
		cfg.Repo = savedRepo
	}
	if savedProxy != "" {
		cfg.GitHubProxy = savedProxy
	}
	if savedDataDir != "" {
		cfg.MasterDataDir = savedDataDir
	}

	envNonEmpty("MIHUB_REPO", &cfg.Repo)
	envNonEmpty("MIHUB_VERSION", &cfg.Version)
	if v, ok := lookupEnv("MIHUB_GITHUB_PROXY"); ok {
		cfg.GitHubProxy = strings.TrimSpace(v)
	}
	envNonEmpty("MIHUB_DATA_DIR", &cfg.MasterDataDir)

	return cfg
}

// CLIEnvPath returns the path to cli.env inside CLIDir.
func (c *Config) CLIEnvPath() string {
	return filepath.Join(c.CLIDir, "cli.env")
}

// MasterServicePath returns the systemd unit path for mihub-master.
func (c *Config) MasterServicePath() string {
	return filepath.Join(c.SystemdDir, "mihub-master.service")
}

// WorkerServicePath returns the systemd unit path for mihub-worker.
func (c *Config) WorkerServicePath() string {
	return filepath.Join(c.SystemdDir, "mihub-worker.service")
}

// WorkerEnvPath returns the path to worker.env inside WorkerEtcDir.
func (c *Config) WorkerEnvPath() string {
	return filepath.Join(c.WorkerEtcDir, "worker.env")
}

// CaddySnippetDirResolved returns the effective directory for MiHub Caddy snippets.
func (c *Config) CaddySnippetDirResolved() string {
	if strings.TrimSpace(c.CaddySnippetDir) != "" {
		return filepath.Clean(c.CaddySnippetDir)
	}
	return filepath.Join(filepath.Dir(c.Caddyfile), "mihub.d")
}

// CaddySnippetFile returns the path to mihub.caddy inside the resolved snippet directory.
func (c *Config) CaddySnippetFile() string {
	return filepath.Join(c.CaddySnippetDirResolved(), "mihub.caddy")
}

// SaveCLIEnv persists repository, branch, proxy, and data dir settings to cli.env when running as root.
func (c *Config) SaveCLIEnv(isRoot bool) error {
	if !isRoot {
		return nil
	}
	if err := os.MkdirAll(c.CLIDir, 0o755); err != nil {
		return err
	}
	content := "MIHUB_REPO=" + c.Repo + "\n" +
		"MIHUB_GITHUB_PROXY=" + c.GitHubProxy + "\n" +
		"MIHUB_DATA_DIR=" + c.MasterDataDir + "\n"
	return os.WriteFile(c.CLIEnvPath(), []byte(content), 0o644)
}

// ReadEnvValue reads the first value matching key=value in filePath.
func ReadEnvValue(filePath, key string) string {
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	prefix := key + "="
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

// ReadUnitEnvValue reads Environment=KEY=VAL from a systemd unit file.
func ReadUnitEnvValue(unitPath, key string) string {
	return strings.TrimSpace(ReadEnvValue(unitPath, "Environment="+key))
}

// LoadSavedWorkerProxyIfEmpty fills GitHubProxy from worker.env if currently unset.
func (c *Config) LoadSavedWorkerProxyIfEmpty() {
	if strings.TrimSpace(c.GitHubProxy) != "" {
		return
	}
	if wp := strings.TrimSpace(ReadEnvValue(c.WorkerEnvPath(), "MIHUB_GITHUB_PROXY")); wp != "" {
		c.GitHubProxy = wp
	}
}

// ResolveMasterDataDir resolves the active Master data directory from systemd unit or config.
func (c *Config) ResolveMasterDataDir() string {
	if fromUnit := ReadUnitEnvValue(c.MasterServicePath(), "MIHUB_DATA_DIR"); fromUnit != "" {
		return fromUnit
	}
	if strings.TrimSpace(c.MasterDataDir) != "" {
		return c.MasterDataDir
	}
	if strings.TrimSpace(c.DefaultDataDir) != "" {
		return c.DefaultDataDir
	}
	return defaultDataDir
}

// ResolveMasterListenAddr resolves the active Master listen address from systemd unit or default.
func (c *Config) ResolveMasterListenAddr() string {
	if fromUnit := ReadUnitEnvValue(c.MasterServicePath(), "MIHUB_LISTEN"); fromUnit != "" {
		return fromUnit
	}
	return defaultListenAddr
}

// GitHubURL prefixes raw with GitHubProxy when configured.
func (c *Config) GitHubURL(raw string) string {
	prefix := strings.TrimSpace(c.GitHubProxy)
	if prefix == "" {
		return raw
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix + raw
}
