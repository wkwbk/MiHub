package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/hkdf"
)

const (
	// CipherPrefix identifies strings encrypted with the MiHub v1 envelope keyring.
	CipherPrefix = "enc:v1:"

	masterKeyFilename = ".master.key"
	keyByteLen        = 32
	gcmNonceLen       = 12
	kidHexLen         = 8
)

var (
	// ErrInvalidCiphertext indicates a malformed or tampered encrypted envelope string.
	ErrInvalidCiphertext = errors.New("secrets: invalid or tampered ciphertext")
	// ErrUnknownKeyID indicates the envelope references a key ID absent from the active keyring.
	ErrUnknownKeyID = errors.New("secrets: unknown key id")
)

type keyEntry struct {
	id   string
	aead cipher.AEAD
}

// Keyring provides AES-256-GCM field-level encryption with key-ID tagging and rotation support.
type Keyring struct {
	mu      sync.RWMutex
	primary keyEntry
	byID    map[string]keyEntry
	ordered []keyEntry
}

// IsEncrypted reports whether s carries the MiHub v1 ciphertext prefix.
func IsEncrypted(s string) bool {
	return strings.HasPrefix(s, CipherPrefix)
}

func buildKeyEntry(rawKey []byte) (keyEntry, error) {
	if len(rawKey) != keyByteLen {
		return keyEntry{}, fmt.Errorf("secrets: key must be %d bytes, got %d", keyByteLen, len(rawKey))
	}
	block, err := aes.NewCipher(rawKey)
	if err != nil {
		return keyEntry{}, fmt.Errorf("secrets: init aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return keyEntry{}, fmt.Errorf("secrets: init gcm: %w", err)
	}
	sum := sha256.Sum256(rawKey)
	kid := hex.EncodeToString(sum[:])[:kidHexLen]
	return keyEntry{id: kid, aead: gcm}, nil
}

// NewKeyring constructs a Keyring where primaryKey encrypts new secrets and previousKeys remain valid for decryption.
func NewKeyring(primaryKey []byte, previousKeys ...[]byte) (*Keyring, error) {
	primary, err := buildKeyEntry(primaryKey)
	if err != nil {
		return nil, err
	}
	byID := map[string]keyEntry{primary.id: primary}
	ordered := []keyEntry{primary}
	for _, prev := range previousKeys {
		if len(prev) == 0 {
			continue
		}
		entry, prevErr := buildKeyEntry(prev)
		if prevErr != nil {
			return nil, prevErr
		}
		if _, exists := byID[entry.id]; !exists {
			byID[entry.id] = entry
			ordered = append(ordered, entry)
		}
	}
	return &Keyring{
		primary: primary,
		byID:    byID,
		ordered: ordered,
	}, nil
}

// DeriveKey32 parses a 32-byte hex/base64 key or derives a 32-byte key via HKDF-SHA256.
func DeriveKey32(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("secrets: empty key material")
	}
	if len(trimmed) == keyByteLen*2 {
		if decoded, err := hex.DecodeString(trimmed); err == nil && len(decoded) == keyByteLen {
			return decoded, nil
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if decoded, err := enc.DecodeString(trimmed); err == nil && len(decoded) == keyByteLen {
			return decoded, nil
		}
	}
	r := hkdf.New(sha256.New, []byte(trimmed), []byte("mihub-master-key-v1"), []byte("aes-256-gcm"))
	derived := make([]byte, keyByteLen)
	if _, err := io.ReadFull(r, derived); err != nil {
		return nil, fmt.Errorf("secrets: derive key: %w", err)
	}
	return derived, nil
}

// LoadOrCreateKeyring loads keys from envMasterKey (comma-separated, primary first) or <dataDir>/.master.key.
// When envMasterKey is empty and no keyfile exists, a fresh random 32-byte keyfile is created atomically with 0600 mode.
func LoadOrCreateKeyring(dataDir, envMasterKey string) (*Keyring, error) {
	if trimmedEnv := strings.TrimSpace(envMasterKey); trimmedEnv != "" {
		var keys [][]byte
		for _, part := range strings.Split(trimmedEnv, ",") {
			p := strings.TrimSpace(part)
			if p == "" {
				continue
			}
			k, err := DeriveKey32(p)
			if err != nil {
				return nil, err
			}
			keys = append(keys, k)
		}
		if len(keys) == 0 {
			return nil, errors.New("secrets: MIHUB_MASTER_KEY contained no valid keys")
		}
		return NewKeyring(keys[0], keys[1:]...)
	}

	cleanDir := strings.TrimSpace(dataDir)
	if cleanDir == "" {
		cleanDir = "./data/master"
	}
	if err := os.MkdirAll(cleanDir, 0o700); err != nil {
		return nil, fmt.Errorf("secrets: create data dir: %w", err)
	}
	keyPath := filepath.Join(cleanDir, masterKeyFilename)
	raw, err := os.ReadFile(keyPath)
	if err == nil {
		k, parseErr := DeriveKey32(string(raw))
		if parseErr != nil {
			return nil, fmt.Errorf("secrets: parse %s: %w", keyPath, parseErr)
		}
		return NewKeyring(k)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("secrets: read %s: %w", keyPath, err)
	}

	fresh := make([]byte, keyByteLen)
	if _, randErr := rand.Read(fresh); randErr != nil {
		return nil, fmt.Errorf("secrets: generate master key: %w", randErr)
	}
	encoded := hex.EncodeToString(fresh) + "\n"

	tmpFile, tmpErr := os.CreateTemp(cleanDir, ".master.key.tmp-*")
	if tmpErr != nil {
		return nil, fmt.Errorf("secrets: create temp keyfile: %w", tmpErr)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, writeErr := tmpFile.WriteString(encoded); writeErr != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("secrets: write temp keyfile: %w", writeErr)
	}
	if chmodErr := tmpFile.Chmod(0o600); chmodErr != nil {
		_ = tmpFile.Close()
		return nil, fmt.Errorf("secrets: chmod temp keyfile: %w", chmodErr)
	}
	if closeErr := tmpFile.Close(); closeErr != nil {
		return nil, fmt.Errorf("secrets: close temp keyfile: %w", closeErr)
	}

	// If another process created the keyfile concurrently, prefer the existing keyfile.
	if existing, readErr := os.ReadFile(keyPath); readErr == nil {
		k, parseErr := DeriveKey32(string(existing))
		if parseErr != nil {
			return nil, fmt.Errorf("secrets: parse existing %s: %w", keyPath, parseErr)
		}
		return NewKeyring(k)
	}
	if renErr := os.Rename(tmpPath, keyPath); renErr != nil {
		if existing, readErr := os.ReadFile(keyPath); readErr == nil {
			k, parseErr := DeriveKey32(string(existing))
			if parseErr == nil {
				return NewKeyring(k)
			}
		}
		return nil, fmt.Errorf("secrets: install %s: %w", keyPath, renErr)
	}
	cleanupTmp = false
	_ = os.Chmod(keyPath, 0o600)
	return NewKeyring(fresh)
}

// PrimaryKeyID returns the short hex identifier of the active encryption key.
func (k *Keyring) PrimaryKeyID() string {
	if k == nil {
		return ""
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.primary.id
}

// EncryptString encrypts plaintext with the primary AES-256-GCM key. Empty strings are preserved as empty.
func (k *Keyring) EncryptString(plaintext string) (string, error) {
	if k == nil || plaintext == "" {
		return plaintext, nil
	}
	k.mu.RLock()
	primary := k.primary
	k.mu.RUnlock()

	nonce := make([]byte, gcmNonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("secrets: generate nonce: %w", err)
	}
	aad := []byte(CipherPrefix + primary.id)
	sealed := primary.aead.Seal(nil, nonce, []byte(plaintext), aad)
	return CipherPrefix + primary.id + ":" +
		base64.RawURLEncoding.EncodeToString(nonce) + ":" +
		base64.RawURLEncoding.EncodeToString(sealed), nil
}

// EnsureEncrypted encrypts val when non-empty and not already encrypted, returning whether encryption occurred.
func (k *Keyring) EnsureEncrypted(val string) (string, bool, error) {
	if k == nil || val == "" || IsEncrypted(val) {
		return val, false, nil
	}
	enc, err := k.EncryptString(val)
	if err != nil {
		return "", false, err
	}
	return enc, true, nil
}

// DecryptString decrypts an enc:v1 envelope string, transparently passing through empty or legacy plaintext strings.
func (k *Keyring) DecryptString(val string) (string, error) {
	if k == nil || val == "" || !IsEncrypted(val) {
		return val, nil
	}
	rest := strings.TrimPrefix(val, CipherPrefix)
	parts := strings.Split(rest, ":")
	if len(parts) != 3 {
		return "", ErrInvalidCiphertext
	}
	kid, nonceB64, ctB64 := parts[0], parts[1], parts[2]
	if len(kid) != kidHexLen {
		return "", ErrInvalidCiphertext
	}
	nonce, err := base64.RawURLEncoding.Strict().DecodeString(nonceB64)
	if err != nil || len(nonce) != gcmNonceLen {
		return "", ErrInvalidCiphertext
	}
	ciphertext, err := base64.RawURLEncoding.Strict().DecodeString(ctB64)
	if err != nil || len(ciphertext) == 0 {
		return "", ErrInvalidCiphertext
	}

	k.mu.RLock()
	entry, ok := k.byID[kid]
	ordered := k.ordered
	k.mu.RUnlock()

	aad := []byte(CipherPrefix + kid)
	if ok {
		plain, openErr := entry.aead.Open(nil, nonce, ciphertext, aad)
		if openErr != nil {
			return "", ErrInvalidCiphertext
		}
		return string(plain), nil
	}
	for _, candidate := range ordered {
		if plain, openErr := candidate.aead.Open(nil, nonce, ciphertext, aad); openErr == nil {
			return string(plain), nil
		}
	}
	return "", ErrUnknownKeyID
}
