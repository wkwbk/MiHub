package config

import (
	"os"
	"strings"
)

// Config holds runtime configuration parsed from flags and environment variables.
type Config struct {
	ListenAddr            string
	AdminToken            string
	WorkerToken           string
	ProbeCoreBin          string
	DataDir               string
	CertsDir              string
	RepoSlug              string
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

// LoadFromEnv loads default configuration from environment variables.
func LoadFromEnv() Config {
	adminToken := EnvOrDefault("MISUB_MASTER_TOKEN", "dev-master-token")
	workerToken := strings.TrimSpace(os.Getenv("MISUB_WORKER_TOKEN"))
	if workerToken == "" {
		workerToken = adminToken
	}

	return Config{
		ListenAddr:            EnvOrDefault("MISUB_MASTER_LISTEN", "127.0.0.1:18080"),
		AdminToken:            adminToken,
		WorkerToken:           workerToken,
		ProbeCoreBin:          EnvOrDefault("MISUB_PROBE_CORE_BIN", ""),
		DataDir:               EnvOrDefault("MISUB_MASTER_DATA", "./data/master"),
		CertsDir:              EnvOrDefault("MISUB_MASTER_CERTS_DIR", "./certs"),
		RepoSlug:              EnvOrDefault("MISUB_REPO", "wkwbk/MiSub-Go"),
		AdminPassword:         strings.TrimSpace(os.Getenv("ADMIN_PASSWORD")),
		CookieSecret:          strings.TrimSpace(os.Getenv("COOKIE_SECRET")),
		CORSOrigins:           SplitCSV(os.Getenv("CORS_ORIGINS")),
		PublicURL:             strings.TrimRight(strings.TrimSpace(os.Getenv("MISUB_PUBLIC_URL")), "/"),
		DevProxyURL:           strings.TrimRight(strings.TrimSpace(os.Getenv("MISUB_DEV_PROXY_URL")), "/"),
		AuthMode:              EnvOrDefault("MISUB_AUTH_MODE", "cookie"),
		DesktopToken:          strings.TrimSpace(os.Getenv("MISUB_DESKTOP_TOKEN")),
		TurnstileSiteKey:      strings.TrimSpace(os.Getenv("TURNSTILE_SITE_KEY")),
		TurnstileSecretKey:    strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY")),
		DisableLoginTurnstile: IsTruthy(os.Getenv("DISABLE_LOGIN_TURNSTILE")),
		DisableLogin2FA:       IsTruthy(os.Getenv("DISABLE_LOGIN_2FA")),
		AllowPrivateFetch:     IsTruthy(os.Getenv("MISUB_ALLOW_PRIVATE_FETCH")),
		CronSecret:            strings.TrimSpace(os.Getenv("CRON_SECRET")),
	}
}
