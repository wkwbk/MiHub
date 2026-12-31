package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

func generateRandomLowerAlnum(length int) (string, error) {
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
	suffix, err := generateRandomLowerAlnum(8)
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

// ResolvePanelBasePath resolves the active panel base path from settings['main'].
func ResolvePanelBasePath(settingsMain map[string]any) string {
	if settingsMain == nil {
		return DefaultPanelBasePath
	}
	return NormalizePanelBasePath(settingsMain["panelBasePath"])
}

// PanelLoginPath returns the canonical login entry route for the given panel base path.
func PanelLoginPath(panelBasePath string) string {
	return NormalizePanelBasePath(panelBasePath)
}

// PanelDashboardPath returns the canonical dashboard route for the given panel base path.
func PanelDashboardPath(panelBasePath string) string {
	return NormalizePanelBasePath(panelBasePath) + "/dashboard"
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

	nextAuth := StoredAuthConfig{
		PasswordHash: passHash,
		CookieSecret: cookieSecret,
		WorkerToken:  workerToken,
	}
	mainMap["panelBasePath"] = panelPath
	delete(mainMap, "myToken")

	if err := settingsRepo.PutJSONBatch(ctx, []repo.SettingsBatchEntry{
		{Key: repo.SettingsKeyAuth, Val: nextAuth},
		{Key: repo.SettingsKeyMain, Val: mainMap},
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
		return "", fmt.Errorf("后台路径与订阅路径前缀不能相同")
	}
	if resolved == DefaultPanelBasePath {
		mainMap["panelBasePath"] = ""
	} else {
		mainMap["panelBasePath"] = resolved
	}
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
	if err := settingsRepo.UpdateMapAtomic(ctx, repo.SettingsKeyAuth, func(cur map[string]any) (bool, error) {
		if _, exists := cur["twoFactor"]; !exists {
			return false, nil
		}
		delete(cur, "twoFactor")
		return true, nil
	}); err != nil {
		return err
	}
	// Also purge any legacy twoFactor key remaining in settings[main] when invoked offline before startup migration.
	return settingsRepo.UpdateMapAtomic(ctx, repo.SettingsKeyMain, func(cur map[string]any) (bool, error) {
		if _, exists := cur["twoFactor"]; !exists {
			return false, nil
		}
		delete(cur, "twoFactor")
		return true, nil
	})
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
	twoFactorEnabled := (authCfg.TwoFactor != nil && authCfg.TwoFactor.Enabled && strings.TrimSpace(authCfg.TwoFactor.Secret) != "") ||
		ExtractTwoFactorConfig(mainMap).Enabled
	panelPath := ResolvePanelBasePath(mainMap)

	return &InstanceInfo{
		DataDir:          dataDir,
		DBPath:           database.Path,
		DBExists:         true,
		PanelPath:        panelPath,
		LoginPath:        PanelLoginPath(panelPath),
		HasPassword:      strings.TrimSpace(authCfg.PasswordHash) != "",
		TwoFactorEnabled: twoFactorEnabled,
	}, nil
}
