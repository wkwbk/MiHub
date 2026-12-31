package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	argon2Time    uint32 = 3
	argon2Memory  uint32 = 64 * 1024
	argon2Threads uint8  = 4
	argon2KeyLen  uint32 = 32
	argon2SaltLen int    = 16
)

// ErrAdminPasswordMissing indicates neither SQLite passwordHash nor ADMIN_PASSWORD is configured.
var ErrAdminPasswordMissing = errors.New(`未检测到管理员密码，请先执行 "mihub-master init" 初始化，或设置 ADMIN_PASSWORD 环境变量`)

// StoredAuthConfig represents the settings['auth'] JSON document in SQLite.
type StoredAuthConfig struct {
	PasswordHash string                 `json:"passwordHash,omitempty"`
	CookieSecret string                 `json:"cookieSecret,omitempty"`
	WorkerToken  string                 `json:"workerToken,omitempty"`
	TwoFactor    *TwoFactorStoredConfig `json:"twoFactor,omitempty"`
}

func cloneTwoFactorConfig(src TwoFactorStoredConfig) TwoFactorStoredConfig {
	out := src
	if src.RecoveryCodeHashes != nil {
		out.RecoveryCodeHashes = append([]string(nil), src.RecoveryCodeHashes...)
	}
	if src.EnabledAt != nil {
		ea := *src.EnabledAt
		out.EnabledAt = &ea
	}
	return out
}

func cloneStoredAuthConfig(cfg StoredAuthConfig) StoredAuthConfig {
	out := cfg
	if cfg.TwoFactor != nil {
		cp := cloneTwoFactorConfig(*cfg.TwoFactor)
		out.TwoFactor = &cp
	}
	return out
}

func hasTwoFactorState(tf TwoFactorStoredConfig) bool {
	return tf.Enabled || strings.TrimSpace(tf.Secret) != "" || strings.TrimSpace(tf.PendingSecret) != "" || len(tf.RecoveryCodeHashes) > 0
}

// NormalizeSecret trims whitespace, strips BOM/zero-width characters, and unwraps matching outer quotes.
func NormalizeSecret(raw string) string {
	s := strings.ReplaceAll(raw, "\uFEFF", "")
	s = strings.ReplaceAll(s, "\u200B", "")
	s = strings.ReplaceAll(s, "\u200C", "")
	s = strings.ReplaceAll(s, "\u200D", "")
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"') {
			s = s[1 : len(s)-1]
		}
	}
	return s
}

// TimingSafeStringEqual hashes both strings with SHA-256 and compares in constant time.
func TimingSafeStringEqual(a, b string) bool {
	sumA := sha256.Sum256([]byte(a))
	sumB := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(sumA[:], sumB[:]) == 1
}

var argon2Sem = make(chan struct{}, 4)

// HashPasswordArgon2id hashes a password using Argon2id and returns a PHC-formatted string.
func HashPasswordArgon2id(password string) (string, error) {
	normalized := NormalizeSecret(password)
	if normalized == "" {
		return "", fmt.Errorf("password must not be empty")
	}
	salt := make([]byte, argon2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate argon2 salt: %w", err)
	}
	argon2Sem <- struct{}{}
	hash := argon2.IDKey([]byte(normalized), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)
	<-argon2Sem
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argon2Memory,
		argon2Time,
		argon2Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}

// VerifyPasswordArgon2id verifies a plaintext password against a PHC Argon2id hash string.
func VerifyPasswordArgon2id(password, encodedHash string) (bool, error) {
	parts := strings.Split(strings.TrimSpace(encodedHash), "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, fmt.Errorf("invalid argon2id hash format")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, fmt.Errorf("unsupported argon2id version")
	}
	var mem, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); err != nil {
		return false, fmt.Errorf("invalid argon2id params")
	}
	if mem < 8192 || mem > 131072 || t < 1 || t > 10 || p < 1 || p > 8 {
		return false, fmt.Errorf("argon2id params out of allowed bounds")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, fmt.Errorf("decode argon2id salt: %w", err)
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, fmt.Errorf("decode argon2id hash: %w", err)
	}
	if len(expected) < 16 || len(expected) > 64 {
		return false, fmt.Errorf("argon2id hash length out of allowed bounds")
	}
	argon2Sem <- struct{}{}
	actual := argon2.IDKey([]byte(NormalizeSecret(password)), salt, t, mem, p, uint32(len(expected)))
	<-argon2Sem
	return subtle.ConstantTimeCompare(actual, expected) == 1, nil
}

// Service provides authentication, session signing, TOTP 2FA, Turnstile, and rate-limiting.
type Service struct {
	settingsRepo         *repo.SettingsRepo
	cacheRepo            *repo.CacheRepo
	sessions             *repo.AuthSessionRepo
	envAdminPassword     string
	envCookieSecret      string
	authMode             string
	desktopToken         string
	bootstrapMu          sync.Mutex
	bootstrapNonces      map[string]time.Time
	turnstileEnv         TurnstileEnv
	disableLogin2FA      bool
	httpClient           *http.Client
	turnstileVerifyURL   string
	authCacheMu          sync.RWMutex
	authCacheLoaded      bool
	authCacheCfg         StoredAuthConfig
	signingKeyCacheValid bool
	signingKeyCache      string
}

// ServiceOptions configures the auth Service.
type ServiceOptions struct {
	SettingsRepo       *repo.SettingsRepo
	CacheRepo          *repo.CacheRepo
	Sessions           *repo.AuthSessionRepo
	EnvAdminPassword   string
	EnvCookieSecret    string
	AuthMode           string
	DesktopToken       string
	TurnstileEnv       TurnstileEnv
	DisableLogin2FA    bool
	HTTPClient         *http.Client
	TurnstileVerifyURL string
}

// NewService creates a new authentication Service.
func NewService(opts ServiceOptions) *Service {
	mode := strings.ToLower(strings.TrimSpace(opts.AuthMode))
	if mode == "" {
		mode = "cookie"
	}
	client := opts.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	verifyURL := strings.TrimSpace(opts.TurnstileVerifyURL)
	if verifyURL == "" {
		verifyURL = defaultTurnstileSiteverifyURL
	}
	return &Service{
		settingsRepo:       opts.SettingsRepo,
		cacheRepo:          opts.CacheRepo,
		sessions:           opts.Sessions,
		envAdminPassword:   opts.EnvAdminPassword,
		envCookieSecret:    opts.EnvCookieSecret,
		authMode:           mode,
		desktopToken:       strings.TrimSpace(opts.DesktopToken),
		bootstrapNonces:    make(map[string]time.Time),
		turnstileEnv:       opts.TurnstileEnv,
		disableLogin2FA:    opts.DisableLogin2FA,
		httpClient:         client,
		turnstileVerifyURL: verifyURL,
	}
}

// InvalidateAuthCache clears the cached settings['auth'] record and derived session signing key.
func (s *Service) InvalidateAuthCache() {
	s.authCacheMu.Lock()
	s.authCacheLoaded = false
	s.authCacheCfg = StoredAuthConfig{}
	s.signingKeyCacheValid = false
	s.signingKeyCache = ""
	s.authCacheMu.Unlock()
}

func (s *Service) loadStoredAuthFresh(ctx context.Context) (StoredAuthConfig, error) {
	if s.settingsRepo == nil {
		return StoredAuthConfig{}, nil
	}
	var cfg StoredAuthConfig
	_, err := s.settingsRepo.GetJSON(ctx, repo.SettingsKeyAuth, &cfg)
	if err != nil {
		return cfg, err
	}
	s.authCacheMu.Lock()
	signingChanged := !s.authCacheLoaded ||
		s.authCacheCfg.PasswordHash != cfg.PasswordHash ||
		s.authCacheCfg.CookieSecret != cfg.CookieSecret ||
		s.authCacheCfg.WorkerToken != cfg.WorkerToken
	s.authCacheCfg = cloneStoredAuthConfig(cfg)
	s.authCacheLoaded = true
	if signingChanged {
		s.signingKeyCacheValid = false
		s.signingKeyCache = ""
	}
	s.authCacheMu.Unlock()
	return cloneStoredAuthConfig(cfg), nil
}

func (s *Service) loadStoredAuth(ctx context.Context) (StoredAuthConfig, error) {
	s.authCacheMu.RLock()
	if s.authCacheLoaded {
		cfg := cloneStoredAuthConfig(s.authCacheCfg)
		s.authCacheMu.RUnlock()
		return cfg, nil
	}
	s.authCacheMu.RUnlock()

	return s.loadStoredAuthFresh(ctx)
}

func (s *Service) saveStoredAuth(ctx context.Context, cfg StoredAuthConfig) error {
	if s.settingsRepo != nil {
		if err := s.settingsRepo.PutJSON(ctx, repo.SettingsKeyAuth, cfg); err != nil {
			return err
		}
	}
	s.authCacheMu.Lock()
	s.authCacheCfg = cloneStoredAuthConfig(cfg)
	s.authCacheLoaded = true
	s.signingKeyCacheValid = false
	s.signingKeyCache = ""
	s.authCacheMu.Unlock()
	return nil
}

func storedAuthFromMap(m map[string]any) StoredAuthConfig {
	var cfg StoredAuthConfig
	if m == nil {
		return cfg
	}
	if v, ok := m["passwordHash"].(string); ok {
		cfg.PasswordHash = v
	}
	if v, ok := m["cookieSecret"].(string); ok {
		cfg.CookieSecret = v
	}
	if v, ok := m["workerToken"].(string); ok {
		cfg.WorkerToken = v
	}
	tf := ExtractTwoFactorConfig(m)
	if hasTwoFactorState(tf) {
		cp := cloneTwoFactorConfig(tf)
		cfg.TwoFactor = &cp
	}
	return cfg
}

func writeStoredAuthToMap(m map[string]any, cfg StoredAuthConfig) {
	if cfg.PasswordHash != "" {
		m["passwordHash"] = cfg.PasswordHash
	} else {
		delete(m, "passwordHash")
	}
	if cfg.CookieSecret != "" {
		m["cookieSecret"] = cfg.CookieSecret
	} else {
		delete(m, "cookieSecret")
	}
	if cfg.WorkerToken != "" {
		m["workerToken"] = cfg.WorkerToken
	} else {
		delete(m, "workerToken")
	}
	if cfg.TwoFactor != nil && hasTwoFactorState(*cfg.TwoFactor) {
		m["twoFactor"] = cloneTwoFactorConfig(*cfg.TwoFactor)
	} else {
		delete(m, "twoFactor")
	}
}

func (s *Service) updateStoredAuthAtomic(ctx context.Context, mutate func(*StoredAuthConfig) (bool, error)) (StoredAuthConfig, error) {
	var finalCfg StoredAuthConfig
	if s.settingsRepo == nil {
		s.authCacheMu.Lock()
		finalCfg = cloneStoredAuthConfig(s.authCacheCfg)
		save, err := mutate(&finalCfg)
		if err != nil {
			s.authCacheMu.Unlock()
			return StoredAuthConfig{}, err
		}
		if save {
			s.authCacheCfg = cloneStoredAuthConfig(finalCfg)
			s.authCacheLoaded = true
			s.signingKeyCacheValid = false
			s.signingKeyCache = ""
		}
		s.authCacheMu.Unlock()
		return cloneStoredAuthConfig(finalCfg), nil
	}

	err := s.settingsRepo.UpdateMapAtomic(ctx, repo.SettingsKeyAuth, func(cur map[string]any) (bool, error) {
		cfg := storedAuthFromMap(cur)
		save, err := mutate(&cfg)
		if err != nil {
			return false, err
		}
		finalCfg = cloneStoredAuthConfig(cfg)
		if !save {
			return false, nil
		}
		writeStoredAuthToMap(cur, cfg)
		return true, nil
	})
	if err != nil {
		return StoredAuthConfig{}, err
	}

	s.authCacheMu.Lock()
	s.authCacheCfg = cloneStoredAuthConfig(finalCfg)
	s.authCacheLoaded = true
	s.signingKeyCacheValid = false
	s.signingKeyCache = ""
	s.authCacheMu.Unlock()
	return cloneStoredAuthConfig(finalCfg), nil
}

// GetTwoFactorConfig loads the persisted TOTP 2FA configuration from settings['auth'].
func (s *Service) GetTwoFactorConfig(ctx context.Context) (TwoFactorStoredConfig, error) {
	cfg, err := s.loadStoredAuthFresh(ctx)
	if err != nil {
		return TwoFactorStoredConfig{}, err
	}
	if cfg.TwoFactor == nil {
		return TwoFactorStoredConfig{}, nil
	}
	tf := cloneTwoFactorConfig(*cfg.TwoFactor)
	tf.Secret = strings.TrimSpace(tf.Secret)
	tf.PendingSecret = strings.TrimSpace(tf.PendingSecret)
	tf.Enabled = tf.Enabled && tf.Secret != ""
	return tf, nil
}

// UpdateTwoFactorConfig atomically reads, transforms, and persists settings['auth'].twoFactor.
func (s *Service) UpdateTwoFactorConfig(ctx context.Context, mutate func(cur TwoFactorStoredConfig) (TwoFactorStoredConfig, bool, error)) (TwoFactorStoredConfig, error) {
	var out TwoFactorStoredConfig
	_, err := s.updateStoredAuthAtomic(ctx, func(cfg *StoredAuthConfig) (bool, error) {
		var cur TwoFactorStoredConfig
		if cfg.TwoFactor != nil {
			cur = cloneTwoFactorConfig(*cfg.TwoFactor)
			cur.Secret = strings.TrimSpace(cur.Secret)
			cur.PendingSecret = strings.TrimSpace(cur.PendingSecret)
			cur.Enabled = cur.Enabled && cur.Secret != ""
		}
		next, save, err := mutate(cur)
		if err != nil {
			return false, err
		}
		out = cloneTwoFactorConfig(next)
		if !save {
			return false, nil
		}
		if hasTwoFactorState(next) {
			cp := cloneTwoFactorConfig(next)
			cfg.TwoFactor = &cp
		} else {
			cfg.TwoFactor = nil
		}
		return true, nil
	})
	if err != nil {
		return TwoFactorStoredConfig{}, err
	}
	return out, nil
}

// SetAdminPasswordHash persists an Argon2id password hash to settings['auth'].
func (s *Service) SetAdminPasswordHash(ctx context.Context, plaintext string) error {
	hash, err := HashPasswordArgon2id(plaintext)
	if err != nil {
		return err
	}
	_, err = s.updateStoredAuthAtomic(ctx, func(cfg *StoredAuthConfig) (bool, error) {
		cfg.PasswordHash = hash
		return true, nil
	})
	return err
}

// GetStoredAuth loads settings['auth'] from SQLite.
func (s *Service) GetStoredAuth(ctx context.Context) (StoredAuthConfig, error) {
	return s.loadStoredAuthFresh(ctx)
}

// HasStoredPassword reports whether an Argon2id password hash is persisted in SQLite.
func (s *Service) HasStoredPassword(ctx context.Context) (bool, error) {
	cfg, err := s.loadStoredAuthFresh(ctx)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(cfg.PasswordHash) != "", nil
}

// HasEffectivePassword reports whether either a SQLite password hash or ADMIN_PASSWORD env var is configured.
func (s *Service) HasEffectivePassword(ctx context.Context) (bool, error) {
	hasStored, err := s.HasStoredPassword(ctx)
	if err != nil {
		return false, err
	}
	if hasStored {
		return true, nil
	}
	return NormalizeSecret(s.envAdminPassword) != "", nil
}

// EnsureWorkerToken returns the persisted Worker token in settings['auth'], or generates and persists a random 32-byte hex token.
func (s *Service) EnsureWorkerToken(ctx context.Context) (string, error) {
	cfg, err := s.loadStoredAuth(ctx)
	if err != nil {
		return "", err
	}
	if existing := strings.TrimSpace(cfg.WorkerToken); existing != "" {
		return existing, nil
	}
	updated, err := s.updateStoredAuthAtomic(ctx, func(cur *StoredAuthConfig) (bool, error) {
		if existing := strings.TrimSpace(cur.WorkerToken); existing != "" {
			return false, nil
		}
		generated, err := GenerateRandomHex(32)
		if err != nil {
			return false, fmt.Errorf("generate worker token: %w", err)
		}
		cur.WorkerToken = generated
		return true, nil
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(updated.WorkerToken), nil
}

// UpdatePasswordAndRotateCookieSecret validates and hashes newPlaintext, rotates COOKIE_SECRET to revoke existing sessions, and preserves WorkerToken.
func (s *Service) UpdatePasswordAndRotateCookieSecret(ctx context.Context, newPlaintext string) error {
	normalized := NormalizeSecret(newPlaintext)
	if len(normalized) < 8 {
		return fmt.Errorf("新密码长度至少为 8 位")
	}
	if len(normalized) > 128 {
		return fmt.Errorf("新密码长度不能超过 128 位")
	}
	hash, err := HashPasswordArgon2id(normalized)
	if err != nil {
		return err
	}
	newSecret, err := GenerateRandomHex(32)
	if err != nil {
		return fmt.Errorf("rotate cookie secret: %w", err)
	}
	_, err = s.updateStoredAuthAtomic(ctx, func(cfg *StoredAuthConfig) (bool, error) {
		cfg.PasswordHash = hash
		cfg.CookieSecret = newSecret
		return true, nil
	})
	if err != nil {
		return err
	}
	return s.RevokeAllSessions(ctx)
}

// VerifyAdminPassword checks SQLite Argon2id passwordHash first and falls back to ADMIN_PASSWORD env.
func (s *Service) VerifyAdminPassword(ctx context.Context, input string) (bool, error) {
	cfg, err := s.loadStoredAuthFresh(ctx)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(cfg.PasswordHash) != "" {
		return VerifyPasswordArgon2id(input, cfg.PasswordHash)
	}
	expected := NormalizeSecret(s.envAdminPassword)
	if expected == "" {
		return false, ErrAdminPasswordMissing
	}
	return TimingSafeStringEqual(NormalizeSecret(input), expected), nil
}

// IsTwoFactorDisabledByEnv reports whether DISABLE_LOGIN_2FA=true is active.
func (s *Service) IsTwoFactorDisabledByEnv() bool {
	return s.disableLogin2FA
}

// TurnstileEnv returns Turnstile environment defaults.
func (s *Service) TurnstileEnv() TurnstileEnv {
	return s.turnstileEnv
}
