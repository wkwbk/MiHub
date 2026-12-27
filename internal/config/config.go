package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/wkwbk/MiHub/internal/releaseutil"
)

// Config holds runtime configuration parsed from flags and environment variables.
type Config struct {
	ListenAddr            string
	WorkerToken           string
	ProbeCoreBin          string
	ProbeXrayBin          string
	ProbeMihomoBin        string
	DataDir               string
	CertsDir              string
	TLSCertFile           string
	TLSKeyFile            string
	DisableTLS            bool
	RepoSlug              string
	GitHubToken           string
	MasterKey             string
	AdminPassword         string
	CookieSecret          string
	CORSOrigins           []string
	PublicURL             string
	DevProxyURL           string
	AuthMode              string
	DesktopToken          string
	TurnstileSiteKey      string
	TurnstileSecretKey    string
	DisableLoginTurnstile bool
	DisableLogin2FA       bool
	AllowPrivateFetch     bool
	CronSecret            string
	LogLevel              string
	LogFormat             string
	LogDir                string
	LogHTTPAll            bool
	LogMaxSizeMB          int
	LogMaxBackups         int
	LogMaxAgeDays         int
	PprofListen           string
}

// EnvOrDefault returns trimmed environment variable value or fallback when empty.
func EnvOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// SplitCSV parses a comma-separated string into trimmed non-empty items.
func SplitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// IsTruthy checks whether an environment flag equals "true" case-insensitively.
func IsTruthy(raw string) bool {
	return strings.EqualFold(strings.TrimSpace(raw), "true")
}

func envIntOrDefault(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

// LoadFromEnv loads default configuration from environment variables.
func LoadFromEnv() Config {
	return Config{
		ListenAddr:            EnvOrDefault("MIHUB_LISTEN", "127.0.0.1:18080"),
		WorkerToken:           EnvOrDefault("MIHUB_WORKER_TOKEN", ""),
		ProbeCoreBin:          EnvOrDefault("MIHUB_PROBE_CORE_BIN", ""),
		ProbeXrayBin:          EnvOrDefault("MIHUB_PROBE_XRAY_BIN", ""),
		ProbeMihomoBin:        EnvOrDefault("MIHUB_PROBE_MIHOMO_BIN", ""),
		DataDir:               EnvOrDefault("MIHUB_DATA_DIR", "./data/master"),
		CertsDir:              EnvOrDefault("MIHUB_CERTS_DIR", ""),
		TLSCertFile:           EnvOrDefault("MIHUB_TLS_CERT", ""),
		TLSKeyFile:            EnvOrDefault("MIHUB_TLS_KEY", ""),
		DisableTLS:            IsTruthy(os.Getenv("MIHUB_DISABLE_TLS")),
		RepoSlug:              EnvOrDefault("MIHUB_REPO", releaseutil.RepoMiHub),
		GitHubToken:           strings.TrimSpace(os.Getenv("GITHUB_TOKEN")),
		MasterKey:             strings.TrimSpace(os.Getenv("MIHUB_MASTER_KEY")),
		AdminPassword:         strings.TrimSpace(os.Getenv("ADMIN_PASSWORD")),
		CookieSecret:          strings.TrimSpace(os.Getenv("COOKIE_SECRET")),
		CORSOrigins:           SplitCSV(os.Getenv("CORS_ORIGINS")),
		PublicURL:             strings.TrimRight(EnvOrDefault("MIHUB_PUBLIC_URL", ""), "/"),
		DevProxyURL:           strings.TrimRight(EnvOrDefault("MIHUB_DEV_PROXY_URL", ""), "/"),
		AuthMode:              EnvOrDefault("MIHUB_AUTH_MODE", "cookie"),
		DesktopToken:          EnvOrDefault("MIHUB_DESKTOP_TOKEN", ""),
		TurnstileSiteKey:      strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		TurnstileSecretKey:    strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")),
		DisableLoginTurnstile: IsTruthy(os.Getenv("DISABLE_LOGIN_TURNSTILE")),
		DisableLogin2FA:       IsTruthy(os.Getenv("DISABLE_LOGIN_2FA")),
		AllowPrivateFetch:     IsTruthy(EnvOrDefault("MIHUB_ALLOW_PRIVATE_FETCH", "")),
		CronSecret:            strings.TrimSpace(os.Getenv("CRON_SECRET")),
		LogLevel:              EnvOrDefault("MIHUB_LOG_LEVEL", "info"),
		LogFormat:             EnvOrDefault("MIHUB_LOG_FORMAT", "text"),
		LogDir:                EnvOrDefault("MIHUB_LOG_DIR", ""),
		LogHTTPAll:            IsTruthy(os.Getenv("MIHUB_LOG_HTTP_ALL")),
		LogMaxSizeMB:          envIntOrDefault("MIHUB_LOG_MAX_SIZE_MB", 20),
		LogMaxBackups:         envIntOrDefault("MIHUB_LOG_MAX_BACKUPS", 5),
		LogMaxAgeDays:         envIntOrDefault("MIHUB_LOG_MAX_AGE_DAYS", 14),
		PprofListen:           EnvOrDefault("MIHUB_PPROF_LISTEN", ""),
	}
}
