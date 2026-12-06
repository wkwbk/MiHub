package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	// DefaultPanelBasePath is the built-in admin panel path prefix when no custom stealth base path is configured.
	DefaultPanelBasePath = "/panel"

	passwordUpperChars = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	passwordLowerChars = "abcdefghijkmnpqrstuvwxyz"
	passwordDigitChars = "23456789"
	passwordAllChars   = passwordUpperChars + passwordLowerChars + passwordDigitChars
	tokenLowerAlnum    = passwordLowerChars + passwordDigitChars
)

// InitResult summarizes the outcome of offline Master initialization.
type InitResult struct {
	AlreadyInitialized bool
	DataDir            string
	DBPath             string
	PanelPath          string
	LoginPath          string
	AdminPassword      string
	SubToken           string
	WorkerToken        string
}

// InstanceInfo describes non-sensitive Master runtime metadata inspected from disk/SQLite.
type InstanceInfo struct {
	DataDir          string
	DBPath           string
	DBExists         bool
	PanelPath        string
	LoginPath        string
	HasPassword      bool
	TwoFactorEnabled bool
}

func randomCharFrom(alphabet string) (byte, error) {
	if len(alphabet) == 0 {
		return 0, fmt.Errorf("empty random alphabet")
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
	if err != nil {
		return 0, fmt.Errorf("crypto/rand.Int: %w", err)
	}
	return alphabet[n.Int64()], nil
}

// GenerateRandomHex returns hex-encoded numBytes random bytes.
func GenerateRandomHex(numBytes int) (string, error) {
	if numBytes <= 0 {
		numBytes = 32
	}
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("crypto/rand.Read: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// GenerateRandomPassword generates an unambiguous alphanumeric password using crypto/rand.
func GenerateRandomPassword(length int) (string, error) {
	if length <= 0 {
		length = 16
	}
	buf := make([]byte, length)
	classes := []string{passwordUpperChars, passwordLowerChars, passwordDigitChars}
	idx := 0
	if length >= len(classes) {
		for _, cls := range classes {
			ch, err := randomCharFrom(cls)
			if err != nil {
				return "", err
			}
			buf[idx] = ch
			idx++
		}
	}
	for ; idx < length; idx++ {
		ch, err := randomCharFrom(passwordAllChars)
		if err != nil {
			return "", err
		}
		buf[idx] = ch
	}
	for i := len(buf) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return "", fmt.Errorf("crypto/rand.Int shuffle: %w", err)
		}
		j := int(jBig.Int64())
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf), nil
}

// GenerateRandomSubToken generates a random lowercase alphanumeric subscription token.
func GenerateRandomSubToken(length int) (string, error) {
	if length <= 0 {
		length = 16
	}
	buf := make([]byte, length)
	for i := 0; i < length; i++ {
		ch, err := randomCharFrom(tokenLowerAlnum)
		if err != nil {
			return "", err
		}
		buf[i] = ch
	}
	return string(buf), nil
}

// GenerateRandomPanelPath generates a stealth panel base path formatted as /m-<8 lowercase alnum>.
func GenerateRandomPanelPath() (string, error) {
	suffix, err := GenerateRandomSubToken(8)
	if err != nil {
		return "", err
	}
	return "/m-" + suffix, nil
}

// NormalizePanelBasePath normalizes settings['main'].panelBasePath with "/panel" fallback.
func NormalizePanelBasePath(raw any) string {
	s, _ := raw.(string)
	trimmed := strings.Trim(strings.TrimSpace(s), "/")
	if trimmed == "" || strings.EqualFold(trimmed, "panel") {
		return DefaultPanelBasePath
	}
	return "/" + trimmed
}

// ResolvePanelBasePath resolves the active panel base path from settings['main'],
// falling back to legacy customLoginPath if panelBasePath is not yet set.
func ResolvePanelBasePath(settingsMain map[string]any) string {
	if settingsMain == nil {
		return DefaultPanelBasePath
	}
	if raw, exists := settingsMain["panelBasePath"]; exists {
		return NormalizePanelBasePath(raw)
	}
	if raw, exists := settingsMain["customLoginPath"]; exists {
		s, _ := raw.(string)
		trimmed := strings.Trim(strings.TrimSpace(s), "/")
		if trimmed == "" || strings.EqualFold(trimmed, "login") || strings.EqualFold(trimmed, "panel") {
			return DefaultPanelBasePath
		}
		return "/" + trimmed
	}
	return DefaultPanelBasePath
}

// PanelLoginPath returns the canonical login route for the given panel base path.
func PanelLoginPath(panelBasePath string) string {
	return NormalizePanelBasePath(panelBasePath) + "/login"
}

// IsCustomPanelBasePath reports whether panelBasePath overrides the default /panel prefix.
func IsCustomPanelBasePath(panelBasePath string) bool {
	return NormalizePanelBasePath(panelBasePath) != DefaultPanelBasePath
}

// ValidateCustomPanelPath validates an explicit panel base path provided via settings or CLI.
func ValidateCustomPanelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("管理后台路径必须以 / 开头")
	}
	if strings.Contains(trimmed, "//") {
		return "", fmt.Errorf("管理后台路径不能包含连续斜杠 //")
	}
	normalized := "/" + strings.Trim(trimmed, "/")
	if normalized == "/" {
		return "", fmt.Errorf("管理后台路径不能为根路径 /")
	}
	for i := 0; i < len(normalized); i++ {
		c := normalized[i]
		isValid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '/'
		if !isValid {
			return "", fmt.Errorf("管理后台路径仅允许字母、数字、下划线、中划线和斜杠")
		}
	}
	if repo.IsReservedPanelPath(normalized) {
		return "", fmt.Errorf("/%s 是系统保留路径，不可用作管理后台路径", repo.GetPathRootSegment(normalized))
	}
	if strings.EqualFold(normalized, DefaultPanelBasePath) {
		return DefaultPanelBasePath, nil
	}
	return normalized, nil
}

func resolveSubPathRootSegment(mainMap map[string]any) string {
	subToken := "sub"
	if mainMap != nil {
		if raw, ok := mainMap["profileToken"].(string); ok {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				subToken = trimmed
			}
		}
	}
	return repo.GetPathRootSegment(subToken)
}

// MigrateLegacyPanelBasePathInMap converts legacy customLoginPath into panelBasePath in-place.
// Returns true if mainMap was modified.
func MigrateLegacyPanelBasePathInMap(mainMap map[string]any) bool {
	if mainMap == nil {
		return false
	}
	rawLegacy, hasLegacy := mainMap["customLoginPath"]
	if !hasLegacy {
		return false
	}
	if _, hasPanel := mainMap["panelBasePath"]; !hasPanel {
		legacyStr, _ := rawLegacy.(string)
		trimmed := strings.Trim(strings.TrimSpace(legacyStr), "/")
		if trimmed == "" || strings.EqualFold(trimmed, "login") || strings.EqualFold(trimmed, "panel") {
			mainMap["panelBasePath"] = ""
		} else if validated, err := ValidateCustomPanelPath("/" + trimmed); err == nil && validated != DefaultPanelBasePath && !strings.EqualFold(repo.GetPathRootSegment(validated), resolveSubPathRootSegment(mainMap)) {
			mainMap["panelBasePath"] = validated
		} else {
			mainMap["panelBasePath"] = ""
		}
	}
	delete(mainMap, "customLoginPath")
	return true
}

// MigrateLegacyPanelBasePath idempotently migrates settings['main'].customLoginPath to panelBasePath.
func MigrateLegacyPanelBasePath(ctx context.Context, settings *repo.SettingsRepo) error {
	if settings == nil {
		return nil
	}
	mainMap, found, err := settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil || !found || mainMap == nil {
		return err
	}
	if !MigrateLegacyPanelBasePathInMap(mainMap) {
		return nil
	}
	return settings.PutJSON(ctx, repo.SettingsKeyMain, mainMap)
}

// InitDatabase performs first-time random credential generation and writes settings['auth'] + settings['main'] atomically.
// When an admin password hash already exists and force is false, existing state is preserved untouched.
func InitDatabase(ctx context.Context, database *db.DB, dataDir string, force bool) (*InitResult, error) {
	if database == nil {
		return nil, fmt.Errorf("database is required")
	}
	settingsRepo := repo.NewSettingsRepo(database)

	var authCfg StoredAuthConfig
	if _, err := settingsRepo.GetJSON(ctx, repo.SettingsKeyAuth, &authCfg); err != nil {
		return nil, err
	}
	mainMap, _, err := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}

	if strings.TrimSpace(authCfg.PasswordHash) != "" && !force {
		panelPath := ResolvePanelBasePath(mainMap)
		return &InitResult{
			AlreadyInitialized: true,
			DataDir:            dataDir,
			DBPath:             database.Path,
			PanelPath:          panelPath,
			LoginPath:          PanelLoginPath(panelPath),
		}, nil
	}

	plainPass, err := GenerateRandomPassword(16)
	if err != nil {
		return nil, err
	}
	passHash, err := HashPasswordArgon2id(plainPass)
	if err != nil {
		return nil, err
	}
	cookieSecret, err := GenerateRandomHex(32)
	if err != nil {
		return nil, err
	}
	workerToken, err := GenerateRandomHex(32)
	if err != nil {
		return nil, err
	}
	panelPath, err := GenerateRandomPanelPath()
	if err != nil {
		return nil, err
	}

	subToken, _ := mainMap["myToken"].(string)
	subToken = strings.TrimSpace(subToken)
	if subToken == "" || strings.EqualFold(subToken, "auto") || strings.EqualFold(subToken, "default") {
		subToken, err = GenerateRandomSubToken(16)
		if err != nil {
			return nil, err
		}
	}

	nextAuth := StoredAuthConfig{
		PasswordHash: passHash,
		CookieSecret: cookieSecret,
		WorkerToken:  workerToken,
	}
	mainMap["panelBasePath"] = panelPath
	delete(mainMap, "customLoginPath")
	mainMap["myToken"] = subToken

	authJSON, err := json.Marshal(nextAuth)
	if err != nil {
		return nil, fmt.Errorf("marshal settings[%s]: %w", repo.SettingsKeyAuth, err)
	}
	mainJSON, err := json.Marshal(mainMap)
	if err != nil {
		return nil, fmt.Errorf("marshal settings[%s]: %w", repo.SettingsKeyMain, err)
	}

	const upsertSQL = `INSERT INTO settings (key, value, created_at, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`
	if err := database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(txCtx, upsertSQL, repo.SettingsKeyAuth, string(authJSON)); err != nil {
			return fmt.Errorf("persist settings[%s]: %w", repo.SettingsKeyAuth, err)
		}
		if _, err := tx.ExecContext(txCtx, upsertSQL, repo.SettingsKeyMain, string(mainJSON)); err != nil {
			return fmt.Errorf("persist settings[%s]: %w", repo.SettingsKeyMain, err)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return &InitResult{
		AlreadyInitialized: false,
		DataDir:            dataDir,
		DBPath:             database.Path,
		PanelPath:          panelPath,
		LoginPath:          PanelLoginPath(panelPath),
		AdminPassword:      plainPass,
		SubToken:           subToken,
		WorkerToken:        workerToken,
	}, nil
}

// ResetPassword updates the persisted Argon2id password hash and rotates COOKIE_SECRET to revoke all active sessions.
func ResetPassword(ctx context.Context, database *db.DB, newPassword string) error {
	if database == nil {
		return fmt.Errorf("database is required")
	}
	svc := NewService(ServiceOptions{
		SettingsRepo: repo.NewSettingsRepo(database),
	})
	return svc.UpdatePasswordAndRotateCookieSecret(ctx, newPassword)
}

// ResetPanelPath updates settings['main'].panelBasePath to customPath (or generates a new random stealth path if empty).
func ResetPanelPath(ctx context.Context, database *db.DB, customPath string) (string, error) {
	if database == nil {
		return "", fmt.Errorf("database is required")
	}
	var resolved string
	var err error
	if strings.TrimSpace(customPath) == "" {
		resolved, err = GenerateRandomPanelPath()
	} else {
		resolved, err = ValidateCustomPanelPath(customPath)
	}
	if err != nil {
		return "", err
	}

	settingsRepo := repo.NewSettingsRepo(database)
	mainMap, _, err := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(customPath) != "" && strings.EqualFold(repo.GetPathRootSegment(resolved), resolveSubPathRootSegment(mainMap)) {
		return "", fmt.Errorf("管理后台路径与订阅 URL 路径的一级前缀不能相同")
	}
	if resolved == DefaultPanelBasePath {
		mainMap["panelBasePath"] = ""
	} else {
		mainMap["panelBasePath"] = resolved
	}
	delete(mainMap, "customLoginPath")
	if err := settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, mainMap); err != nil {
		return "", err
	}
	return resolved, nil
}

// DisableTwoFactor disables 2FA and clears stored TOTP secrets and recovery codes.
func DisableTwoFactor(ctx context.Context, database *db.DB) error {
	if database == nil {
		return fmt.Errorf("database is required")
	}
	settingsRepo := repo.NewSettingsRepo(database)
	mainMap, _, err := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return err
	}
	mainMap["twoFactor"] = TwoFactorStoredConfig{
		Enabled:            false,
		Secret:             "",
		PendingSecret:      "",
		RecoveryCodeHashes: []string{},
		EnabledAt:          nil,
	}
	return settingsRepo.PutJSON(ctx, repo.SettingsKeyMain, mainMap)
}

// ReadInstanceInfo inspects non-sensitive runtime status without creating an uninitialized SQLite file.
func ReadInstanceInfo(ctx context.Context, dataDir string) (*InstanceInfo, error) {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = "./data/master"
	}
	dbPath := db.ResolvePath(dataDir)
	absDB, err := filepath.Abs(dbPath)
	if err != nil {
		absDB = dbPath
	}

	if _, statErr := os.Stat(dbPath); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return &InstanceInfo{
				DataDir:          dataDir,
				DBPath:           absDB,
				DBExists:         false,
				PanelPath:        DefaultPanelBasePath,
				LoginPath:        PanelLoginPath(DefaultPanelBasePath),
				HasPassword:      false,
				TwoFactorEnabled: false,
			}, nil
		}
		return nil, fmt.Errorf("stat database %s: %w", absDB, statErr)
	}

	database, err := db.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = database.Close() }()

	settingsRepo := repo.NewSettingsRepo(database)
	var authCfg StoredAuthConfig
	if _, err := settingsRepo.GetJSON(ctx, repo.SettingsKeyAuth, &authCfg); err != nil {
		return nil, err
	}
	mainMap, _, err := settingsRepo.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}
	twoFactor := ExtractTwoFactorConfig(mainMap)
	panelPath := ResolvePanelBasePath(mainMap)

	return &InstanceInfo{
		DataDir:          dataDir,
		DBPath:           database.Path,
		DBExists:         true,
		PanelPath:        panelPath,
		LoginPath:        PanelLoginPath(panelPath),
		HasPassword:      strings.TrimSpace(authCfg.PasswordHash) != "",
		TwoFactorEnabled: twoFactor.Enabled,
	}, nil
}
