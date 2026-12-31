package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	recoveryAlphabet   = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	recoveryCodePrefix = "mihub-2fa-rc:"
	DefaultTotpStepSec = int64(30)
	DefaultTotpDigits  = 6
	DefaultTotpWindow  = 1
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// TwoFactorStoredConfig represents the persisted TOTP 2FA configuration under settings['auth'].twoFactor.
type TwoFactorStoredConfig struct {
	Enabled            bool     `json:"enabled"`
	Secret             string   `json:"secret"`
	PendingSecret      string   `json:"pendingSecret,omitempty"`
	RecoveryCodeHashes []string `json:"recoveryCodeHashes,omitempty"`
	EnabledAt          *string  `json:"enabledAt"`
}

// GenerateTotpSecret generates byteLength random bytes encoded as unpadded Base32.
func GenerateTotpSecret(byteLength int) (string, error) {
	if byteLength <= 0 {
		byteLength = 20
	}
	buf := make([]byte, byteLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate totp secret: %w", err)
	}
	return base32NoPad.EncodeToString(buf), nil
}

func decodeBase32Secret(secret string) ([]byte, error) {
	cleaned := strings.ToUpper(strings.TrimSpace(secret))
	cleaned = strings.NewReplacer(" ", "", "\t", "", "\r", "", "\n", "", "-", "", "=", "").Replace(cleaned)
	if cleaned == "" {
		return nil, fmt.Errorf("empty totp secret")
	}
	return base32NoPad.DecodeString(cleaned)
}

// GenerateTotpCodeAt generates an RFC 6238 HMAC-SHA1 TOTP code for timestampMs.
func GenerateTotpCodeAt(secret string, timestampMs, stepSec int64, digits int) (string, error) {
	key, err := decodeBase32Secret(secret)
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("invalid totp secret")
	}
	if stepSec <= 0 {
		stepSec = DefaultTotpStepSec
	}
	if digits <= 0 {
		digits = DefaultTotpDigits
	}
	counter := uint64(timestampMs / 1000 / stepSec)
	var counterBytes [8]byte
	binary.BigEndian.PutUint64(counterBytes[:], counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(counterBytes[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	codeNum := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]&0xff) << 16) |
		(uint32(sum[offset+2]&0xff) << 8) |
		uint32(sum[offset+3]&0xff)

	mod := uint32(1)
	for i := 0; i < digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, codeNum%mod), nil
}

// VerifyTotpCode verifies code at time.Now() with ±1 step window.
func VerifyTotpCode(secret, code string) bool {
	return VerifyTotpCodeAt(secret, code, time.Now().UnixMilli(), DefaultTotpWindow, DefaultTotpStepSec, DefaultTotpDigits)
}

// VerifyTotpCodeAt verifies code against timestampMs within ±window steps.
func VerifyTotpCodeAt(secret, code string, timestampMs int64, window int, stepSec int64, digits int) bool {
	ok, _ := VerifyTotpCodeWithStepAt(secret, code, timestampMs, window, stepSec, digits)
	return ok
}

// VerifyTotpCodeWithStepAt verifies code against timestampMs within ±window steps and returns the matched time step.
func VerifyTotpCodeWithStepAt(secret, code string, timestampMs int64, window int, stepSec int64, digits int) (bool, int64) {
	normalized := strings.Join(strings.Fields(code), "")
	if digits <= 0 {
		digits = DefaultTotpDigits
	}
	if len(normalized) != digits {
		return false, 0
	}
	for _, ch := range normalized {
		if ch < '0' || ch > '9' {
			return false, 0
		}
	}
	if stepSec <= 0 {
		stepSec = DefaultTotpStepSec
	}
	baseStep := timestampMs / 1000 / stepSec
	for delta := -window; delta <= window; delta++ {
		candidate, err := GenerateTotpCodeAt(secret, timestampMs+int64(delta)*stepSec*1000, stepSec, digits)
		if err != nil {
			return false, 0
		}
		if subtle.ConstantTimeCompare([]byte(candidate), []byte(normalized)) == 1 {
			return true, baseStep + int64(delta)
		}
	}
	return false, 0
}

// BuildOtpAuthURI builds a standard otpauth://totp/ provisioning URI.
func BuildOtpAuthURI(secret, issuer, account string) string {
	if issuer == "" {
		issuer = "MiHub"
	}
	if account == "" {
		account = "admin"
	}
	cleanIssuer := url.PathEscape(issuer)
	cleanLabel := cleanIssuer + ":" + url.PathEscape(account)
	return fmt.Sprintf(
		"otpauth://totp/%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=30",
		cleanLabel,
		url.QueryEscape(secret),
		url.QueryEscape(issuer),
	)
}

// GenerateRecoveryCodes generates count codes formatted as XXXX-XXXX.
func GenerateRecoveryCodes(count int) ([]string, error) {
	if count <= 0 {
		count = 8
	}
	codes := make([]string, 0, count)
	for i := 0; i < count; i++ {
		var buf [8]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return nil, fmt.Errorf("generate recovery code: %w", err)
		}
		var sb strings.Builder
		for j := 0; j < 8; j++ {
			sb.WriteByte(recoveryAlphabet[int(buf[j])%len(recoveryAlphabet)])
		}
		raw := sb.String()
		codes = append(codes, raw[:4]+"-"+raw[4:])
	}
	return codes, nil
}

// NormalizeRecoveryCode uppercases and strips non-alphanumeric characters.
func NormalizeRecoveryCode(code string) string {
	upper := strings.ToUpper(code)
	var sb strings.Builder
	for i := 0; i < len(upper); i++ {
		c := upper[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

// HashRecoveryCode normalizes and hashes a backup recovery code with SHA-256.
func HashRecoveryCode(code string) string {
	normalized := NormalizeRecoveryCode(code)
	sum := sha256.Sum256([]byte(recoveryCodePrefix + normalized))
	return hex.EncodeToString(sum[:])
}

// VerifyAndConsumeRecoveryCode checks input against stored hashes and returns remaining hashes.
func VerifyAndConsumeRecoveryCode(hashes []string, input string) (bool, []string) {
	normalized := NormalizeRecoveryCode(input)
	if normalized == "" || len(hashes) == 0 {
		return false, hashes
	}
	target := HashRecoveryCode(normalized)
	matchedIdx := -1
	for i, h := range hashes {
		if len(h) == len(target) && subtle.ConstantTimeCompare([]byte(h), []byte(target)) == 1 {
			matchedIdx = i
			break
		}
	}
	if matchedIdx < 0 {
		return false, hashes
	}
	remaining := make([]string, 0, len(hashes)-1)
	for i, h := range hashes {
		if i != matchedIdx {
			remaining = append(remaining, h)
		}
	}
	return true, remaining
}

// ExtractTwoFactorConfig reads settings['main'].twoFactor safely.
func ExtractTwoFactorConfig(settingsMain map[string]any) TwoFactorStoredConfig {
	raw, ok := settingsMain["twoFactor"].(map[string]any)
	if !ok || raw == nil {
		return TwoFactorStoredConfig{}
	}
	secret, _ := raw["secret"].(string)
	secret = strings.TrimSpace(secret)
	pendingSecret, _ := raw["pendingSecret"].(string)
	pendingSecret = strings.TrimSpace(pendingSecret)
	enabledRaw, _ := raw["enabled"].(bool)

	var hashes []string
	if arr, ok := raw["recoveryCodeHashes"].([]any); ok {
		for _, item := range arr {
			if s, ok := item.(string); ok && s != "" {
				hashes = append(hashes, s)
			}
		}
	}
	var enabledAt *string
	if ea, ok := raw["enabledAt"].(string); ok && ea != "" {
		enabledAt = &ea
	}
	return TwoFactorStoredConfig{
		Enabled:            enabledRaw && secret != "",
		Secret:             secret,
		PendingSecret:      pendingSecret,
		RecoveryCodeHashes: hashes,
		EnabledAt:          enabledAt,
	}
}
