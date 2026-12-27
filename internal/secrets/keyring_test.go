package secrets

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeyringRoundTripRotationAndPassthrough(t *testing.T) {
	k1 := make([]byte, 32)
	k2 := make([]byte, 32)
	if _, err := rand.Read(k1); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(k2); err != nil {
		t.Fatal(err)
	}

	ring1, err := NewKeyring(k1)
	if err != nil {
		t.Fatalf("NewKeyring 1: %v", err)
	}

	enc, err := ring1.EncryptString("super-secret-value")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	if !IsEncrypted(enc) || strings.Contains(enc, "super-secret-value") {
		t.Fatalf("expected enc:v1 ciphertext without plaintext, got %q", enc)
	}

	// Empty and legacy plaintext values pass through cleanly.
	if emptyEnc, err := ring1.EncryptString(""); err != nil || emptyEnc != "" {
		t.Fatalf("empty EncryptString = %q, %v", emptyEnc, err)
	}
	if legacy, err := ring1.DecryptString("legacy-plaintext"); err != nil || legacy != "legacy-plaintext" {
		t.Fatalf("legacy DecryptString = %q, %v", legacy, err)
	}

	// Tampered ciphertext must fail closed.
	buf := []byte(enc)
	pos := len(buf) - 2
	if buf[pos] == 'A' {
		buf[pos] = 'B'
	} else {
		buf[pos] = 'A'
	}
	if _, err := ring1.DecryptString(string(buf)); err == nil {
		t.Fatalf("expected tampered ciphertext to fail decryption")
	}

	// Key rotation: primary=k2, previous=k1 decrypts k1 ciphertexts and encrypts under k2.
	ring2, err := NewKeyring(k2, k1)
	if err != nil {
		t.Fatalf("NewKeyring 2: %v", err)
	}
	plain, err := ring2.DecryptString(enc)
	if err != nil || plain != "super-secret-value" {
		t.Fatalf("rotated DecryptString = %q, %v", plain, err)
	}
	enc2, err := ring2.EncryptString("super-secret-value")
	if err != nil {
		t.Fatalf("rotated EncryptString: %v", err)
	}
	if !strings.HasPrefix(enc2, CipherPrefix+ring2.PrimaryKeyID()+":") {
		t.Fatalf("expected new ciphertext tagged with k2 kid %q, got %q", ring2.PrimaryKeyID(), enc2)
	}
}

func TestLoadOrCreateKeyringAndEnvRotation(t *testing.T) {
	dir := t.TempDir()
	ring1, err := LoadOrCreateKeyring(dir, "")
	if err != nil {
		t.Fatalf("LoadOrCreateKeyring 1: %v", err)
	}
	keyPath := filepath.Join(dir, ".master.key")
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read .master.key: %v", err)
	}
	decoded, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(decoded) != 32 {
		t.Fatalf("expected 32-byte hex keyfile, got %q (%v)", string(raw), err)
	}

	ring2, err := LoadOrCreateKeyring(dir, "")
	if err != nil {
		t.Fatalf("LoadOrCreateKeyring 2: %v", err)
	}
	if ring1.PrimaryKeyID() != ring2.PrimaryKeyID() {
		t.Fatalf("expected stable key id across reload: %q != %q", ring1.PrimaryKeyID(), ring2.PrimaryKeyID())
	}

	envOld, err := LoadOrCreateKeyring(dir, "old-passphrase")
	if err != nil {
		t.Fatalf("envOld: %v", err)
	}
	ct, err := envOld.EncryptString("tok-123")
	if err != nil {
		t.Fatal(err)
	}
	envRotated, err := LoadOrCreateKeyring(dir, "new-passphrase,old-passphrase")
	if err != nil {
		t.Fatalf("envRotated: %v", err)
	}
	got, err := envRotated.DecryptString(ct)
	if err != nil || got != "tok-123" {
		t.Fatalf("expected env key rotation decrypt tok-123, got %q (%v)", got, err)
	}
}

func TestMapPathsImmutability(t *testing.T) {
	ring, err := LoadOrCreateKeyring(t.TempDir(), "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	orig := map[string]any{
		"cronSecret": "cron-abc",
		"webdavBackup": map[string]any{
			"endpoint": "https://dav.example.com",
			"password": "dav-password",
		},
	}
	paths := [][]string{{"cronSecret"}, {"webdavBackup", "password"}}

	encMap, changed, err := ring.EncryptMapPaths(orig, paths)
	if err != nil || !changed {
		t.Fatalf("EncryptMapPaths failed: changed=%v err=%v", changed, err)
	}
	if orig["cronSecret"] != "cron-abc" || orig["webdavBackup"].(map[string]any)["password"] != "dav-password" {
		t.Fatalf("EncryptMapPaths mutated original map in place")
	}
	if !IsEncrypted(encMap["cronSecret"].(string)) || !IsEncrypted(encMap["webdavBackup"].(map[string]any)["password"].(string)) {
		t.Fatalf("expected encrypted fields in encMap, got %+v", encMap)
	}

	decMap, err := ring.DecryptMapPaths(encMap, paths)
	if err != nil {
		t.Fatalf("DecryptMapPaths: %v", err)
	}
	if decMap["cronSecret"] != "cron-abc" || decMap["webdavBackup"].(map[string]any)["password"] != "dav-password" {
		t.Fatalf("expected decrypted values restored, got %+v", decMap)
	}
}
