package config

import (
	"reflect"
	"testing"

	"github.com/wkwbk/MiHub/internal/releaseutil"
)

func TestHelpers(t *testing.T) {
	t.Setenv("MIHUB_TEST_ENV_KEY", "  hello  ")
	if got := EnvOrDefault("MIHUB_TEST_ENV_KEY", "fallback"); got != "hello" {
		t.Fatalf("EnvOrDefault got %q, want %q", got, "hello")
	}
	t.Setenv("MIHUB_TEST_ENV_KEY", "   ")
	if got := EnvOrDefault("MIHUB_TEST_ENV_KEY", "fallback"); got != "fallback" {
		t.Fatalf("EnvOrDefault blank got %q, want %q", got, "fallback")
	}

	gotCSV := SplitCSV(" https://a.example , ,http://b.example, ")
	wantCSV := []string{"https://a.example", "http://b.example"}
	if !reflect.DeepEqual(gotCSV, wantCSV) {
		t.Fatalf("SplitCSV got %v, want %v", gotCSV, wantCSV)
	}

	if !IsTruthy("true") || !IsTruthy(" TRUE ") || IsTruthy("false") || IsTruthy("1") || IsTruthy("") {
		t.Fatalf("IsTruthy behavior mismatch")
	}

	t.Setenv("MIHUB_TEST_INT", "42")
	if got := envIntOrDefault("MIHUB_TEST_INT", 10); got != 42 {
		t.Fatalf("envIntOrDefault valid got %d, want 42", got)
	}
	t.Setenv("MIHUB_TEST_INT", "-5")
	if got := envIntOrDefault("MIHUB_TEST_INT", 10); got != 10 {
		t.Fatalf("envIntOrDefault negative got %d, want 10", got)
	}
	t.Setenv("MIHUB_TEST_INT", "abc")
	if got := envIntOrDefault("MIHUB_TEST_INT", 10); got != 10 {
		t.Fatalf("envIntOrDefault invalid got %d, want 10", got)
	}
}

func TestLoadFromEnvDefaultsAndOverrides(t *testing.T) {
	for _, k := range []string{
		"MIHUB_LISTEN", "MIHUB_DATA_DIR", "MIHUB_REPO", "MIHUB_AUTH_MODE",
		"MIHUB_PUBLIC_URL", "MIHUB_DEV_PROXY_URL", "MIHUB_ALLOW_PRIVATE_FETCH",
		"MIHUB_LOG_MAX_SIZE_MB", "GITHUB_TOKEN", "CORS_ORIGINS",
	} {
		t.Setenv(k, "")
	}

	def := LoadFromEnv()
	if def.ListenAddr != "127.0.0.1:18080" || def.DataDir != "./data/master" || def.RepoSlug != releaseutil.RepoMiHub {
		t.Fatalf("unexpected defaults: %+v", def)
	}
	if def.AuthMode != "cookie" || def.LogMaxSizeMB != 20 || def.LogMaxBackups != 5 || def.LogMaxAgeDays != 14 {
		t.Fatalf("unexpected log/auth defaults: %+v", def)
	}
	if def.AllowPrivateFetch || def.GitHubToken != "" {
		t.Fatalf("unexpected bool/token defaults: %+v", def)
	}

	t.Setenv("MIHUB_LISTEN", "0.0.0.0:19090")
	t.Setenv("MIHUB_PUBLIC_URL", "https://panel.example.com///")
	t.Setenv("MIHUB_ALLOW_PRIVATE_FETCH", "true")
	t.Setenv("GITHUB_TOKEN", " ghp_test_123 ")
	t.Setenv("CORS_ORIGINS", "https://a.example, https://b.example")

	cfg := LoadFromEnv()
	if cfg.ListenAddr != "0.0.0.0:19090" || cfg.PublicURL != "https://panel.example.com" {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
	if !cfg.AllowPrivateFetch || cfg.GitHubToken != "ghp_test_123" || len(cfg.CORSOrigins) != 2 {
		t.Fatalf("unexpected flag/token/cors overrides: %+v", cfg)
	}
}
