package backup

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestEncryptAndDecryptPayloadV3RoundTrip(t *testing.T) {
	payload := &BackupPayload{
		Version: CurrentVersion,
		App:     "MiHub",
		Type:    "mihub-backup",
		Scope:   "full",
		Data: BackupDataBlock{
			Subscriptions: []map[string]any{
				{"id": "sub_1", "name": "AirportA", "url": "https://secret.example/sub?token=supersecret"},
			},
			Profiles: []map[string]any{
				{"id": "prof_1", "name": "VIP"},
			},
			RuleTemplates: []map[string]any{},
			Settings: map[string]any{
				"myToken":  "tok_secret_value_12345",
				"botToken": "123456:ABC-DEF-secret",
			},
			AuthSettings: map[string]any{
				"passwordHash": "$2a$10$verysecrethashvalue",
			},
		},
	}

	env, err := EncryptPayload(payload, "CorrectHorseBatteryStaple!99")
	if err != nil {
		t.Fatalf("EncryptPayload: %v", err)
	}
	if !env.Encrypted {
		t.Fatalf("expected Encrypted=true")
	}
	if env.Format != EncryptedFormatV3 {
		t.Fatalf("expected Format=%q, got %q", EncryptedFormatV3, env.Format)
	}
	if env.KDF != "argon2id" {
		t.Fatalf("expected KDF=argon2id, got %q", env.KDF)
	}
	if env.KDFParams.Time != 3 || env.KDFParams.Memory != 65536 || env.KDFParams.Threads != 2 || env.KDFParams.KeyLen != 32 {
		t.Fatalf("unexpected KDFParams: %+v", env.KDFParams)
	}
	if env.Cipher != "aes-256-gcm" {
		t.Fatalf("expected Cipher=aes-256-gcm, got %q", env.Cipher)
	}
	if env.Salt == "" || env.Nonce == "" || env.Ciphertext == "" {
		t.Fatalf("expected non-empty salt/nonce/ciphertext")
	}

	rawJSON, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	rawStr := string(rawJSON)
	for _, secret := range []string{"supersecret", "tok_secret_value_12345", "123456:ABC-DEF-secret", "$2a$10$verysecrethashvalue"} {
		if strings.Contains(rawStr, secret) {
			t.Fatalf("encrypted envelope leaked plaintext secret %q", secret)
		}
	}

	var decodedAny map[string]any
	if err := json.Unmarshal(rawJSON, &decodedAny); err != nil {
		t.Fatalf("unmarshal envelope: %v", err)
	}
	if !IsEncryptedEnvelope(decodedAny) {
		t.Fatalf("expected IsEncryptedEnvelope=true")
	}

	// Empty password must return ErrPasswordRequired.
	if _, err := DecryptEnvelope(decodedAny, ""); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired, got %v", err)
	}

	// Wrong password must return ErrDecryptFailed.
	if _, err := DecryptEnvelope(decodedAny, "wrong-password"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on wrong password, got %v", err)
	}

	// Tampered ciphertext must fail GCM authentication.
	tampered := map[string]any{}
	for k, v := range decodedAny {
		tampered[k] = v
	}
	ct := env.Ciphertext
	if strings.HasSuffix(ct, "A") {
		ct = ct[:len(ct)-1] + "B"
	} else {
		ct = ct[:len(ct)-1] + "A"
	}
	tampered["ciphertext"] = ct
	if _, err := DecryptEnvelope(tampered, "CorrectHorseBatteryStaple!99"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed on tampered ciphertext, got %v", err)
	}

	// Unsupported format AAD mismatch must fail.
	badFormat := map[string]any{}
	for k, v := range decodedAny {
		badFormat[k] = v
	}
	badFormat["format"] = "mihub-backup-v99"
	if _, err := DecryptEnvelope(badFormat, "CorrectHorseBatteryStaple!99"); err == nil {
		t.Fatalf("expected error on unsupported envelope format")
	}

	// Correct password recovers original payload cleanly.
	plainMap, err := DecryptEnvelope(decodedAny, "CorrectHorseBatteryStaple!99")
	if err != nil {
		t.Fatalf("DecryptEnvelope: %v", err)
	}
	normalized, err := NormalizePayload(plainMap)
	if err != nil {
		t.Fatalf("NormalizePayload: %v", err)
	}
	if normalized.Data.Settings["myToken"] != "tok_secret_value_12345" {
		t.Fatalf("expected myToken restored, got %#v", normalized.Data.Settings["myToken"])
	}
	if normalized.Data.AuthSettings["passwordHash"] != "$2a$10$verysecrethashvalue" {
		t.Fatalf("expected passwordHash restored, got %#v", normalized.Data.AuthSettings["passwordHash"])
	}

	// Excessively large KDF memory (>128 MiB) must be rejected before running Argon2id.
	excessMem := map[string]any{}
	for k, v := range decodedAny {
		excessMem[k] = v
	}
	excessMem["kdfParams"] = map[string]any{"time": 3, "memory": 524288, "threads": 2, "keyLen": 32}
	if _, err := DecryptEnvelope(excessMem, "CorrectHorseBatteryStaple!99"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed for excessive KDF memory, got %v", err)
	}
}

func TestEncryptAndDecryptBytesWithPassword(t *testing.T) {
	plaintext := []byte("sqlite-gzip-binary-payload-\x1f\x8b\x08\x00hello-wave1a")
	const pass = "StrongBackupPassphrase!2026"

	if _, err := EncryptBytesWithPassword(plaintext, ""); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired for empty encrypt password, got %v", err)
	}

	enc, err := EncryptBytesWithPassword(plaintext, pass)
	if err != nil {
		t.Fatalf("EncryptBytesWithPassword: %v", err)
	}
	if !IsEncryptedBytes(enc) {
		t.Fatalf("expected IsEncryptedBytes=true")
	}
	if bytes.Contains(enc, []byte("hello-wave1a")) {
		t.Fatalf("encrypted bytes leaked plaintext")
	}

	if _, err := DecryptBytesWithPassword(enc, ""); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("expected ErrPasswordRequired for empty decrypt password, got %v", err)
	}
	if _, err := DecryptBytesWithPassword(enc, "wrong-password"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed for wrong password, got %v", err)
	}

	// Tampered ciphertext byte must fail GCM authentication.
	tampered := append([]byte(nil), enc...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := DecryptBytesWithPassword(tampered, pass); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed for tampered ciphertext, got %v", err)
	}

	// Tampered KDF memory exceeding 128 MiB must fail closed before running Argon2id.
	badKDF := append([]byte(nil), enc...)
	binary.BigEndian.PutUint32(badKDF[12:16], 524288)
	if _, err := DecryptBytesWithPassword(badKDF, pass); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("expected ErrDecryptFailed for excessive KDF memory header, got %v", err)
	}

	dec, err := DecryptBytesWithPassword(enc, pass)
	if err != nil {
		t.Fatalf("DecryptBytesWithPassword: %v", err)
	}
	if !bytes.Equal(dec, plaintext) {
		t.Fatalf("decrypted bytes mismatch: got %x, want %x", dec, plaintext)
	}
}
