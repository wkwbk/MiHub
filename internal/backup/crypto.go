package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	EncryptedFormatV3           = "mihub-backup-v3"
	BinaryEncryptedMagic        = "MHENC3\x00\x01"
	binaryHeaderLen             = 8 + 4 + 4 + 1 + 1 + 1
	binaryNonceLen              = 12
	DefaultArgon2Time    uint32 = 3
	DefaultArgon2Mem     uint32 = 65536
	DefaultArgon2Thrds   uint8  = 2
	DefaultArgon2Key     uint32 = 32
	DefaultSaltLen              = 16
)

var (
	// ErrPasswordRequired indicates an encrypted backup was provided without a password.
	ErrPasswordRequired = errors.New("此备份文件已加密，请输入备份密码")
	// ErrDecryptFailed indicates wrong password or corrupted/tampered encrypted backup ciphertext.
	ErrDecryptFailed = errors.New("备份密码错误或文件已损坏")
	kdfSem           = make(chan struct{}, 2)
)

// Argon2Params records the KDF parameters stored inside the encrypted backup envelope.
type Argon2Params struct {
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
	KeyLen  uint32 `json:"keyLen"`
}

// EncryptedBackupEnvelope represents a Bitwarden-style Argon2id + AES-256-GCM encrypted backup file.
type EncryptedBackupEnvelope struct {
	Encrypted  bool         `json:"encrypted"`
	Format     string       `json:"format"`
	KDF        string       `json:"kdf"`
	KDFParams  Argon2Params `json:"kdfParams"`
	Cipher     string       `json:"cipher"`
	Salt       string       `json:"salt"`
	Nonce      string       `json:"nonce"`
	Ciphertext string       `json:"ciphertext"`
}

// EncryptPayload marshals payload to JSON and encrypts it with Argon2id + AES-256-GCM.
func EncryptPayload(payload *BackupPayload, password string) (*EncryptedBackupEnvelope, error) {
	if payload == nil {
		return nil, fmt.Errorf("备份内容不能为空")
	}
	if password == "" {
		return nil, fmt.Errorf("加密备份密码不能为空")
	}
	plainBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("序列化备份数据失败: %w", err)
	}

	salt := make([]byte, DefaultSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("生成加密盐值失败: %w", err)
	}

	kdfSem <- struct{}{}
	key := argon2.IDKey([]byte(password), salt, DefaultArgon2Time, DefaultArgon2Mem, DefaultArgon2Thrds, DefaultArgon2Key)
	<-kdfSem
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("初始化加密器失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("初始化 GCM 失败: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("生成随机数失败: %w", err)
	}

	sealed := gcm.Seal(nil, nonce, plainBytes, []byte(EncryptedFormatV3))
	return &EncryptedBackupEnvelope{
		Encrypted: true,
		Format:    EncryptedFormatV3,
		KDF:       "argon2id",
		KDFParams: Argon2Params{
			Time:    DefaultArgon2Time,
			Memory:  DefaultArgon2Mem,
			Threads: DefaultArgon2Thrds,
			KeyLen:  DefaultArgon2Key,
		},
		Cipher:     "aes-256-gcm",
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
	}, nil
}

// IsEncryptedEnvelope reports whether raw is a JSON object marking encrypted: true.
func IsEncryptedEnvelope(raw any) bool {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return false
	}
	enc, ok := m["encrypted"].(bool)
	return ok && enc
}

// DecryptEnvelope validates an encrypted envelope, derives the Argon2id key from password,
// authenticates/decrypts with AES-256-GCM, and returns the decoded plaintext JSON object.
func DecryptEnvelope(raw any, password string) (map[string]any, error) {
	m, ok := raw.(map[string]any)
	if !ok || m == nil {
		return nil, ErrDecryptFailed
	}
	if password == "" {
		return nil, ErrPasswordRequired
	}

	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	var env EncryptedBackupEnvelope
	if err := json.Unmarshal(encoded, &env); err != nil {
		return nil, ErrDecryptFailed
	}
	if !env.Encrypted ||
		!strings.EqualFold(strings.TrimSpace(env.Format), EncryptedFormatV3) ||
		!strings.EqualFold(strings.TrimSpace(env.KDF), "argon2id") ||
		!strings.EqualFold(strings.TrimSpace(env.Cipher), "aes-256-gcm") {
		return nil, ErrDecryptFailed
	}
	if env.KDFParams.Time < 1 || env.KDFParams.Time > 10 ||
		env.KDFParams.Memory < 8192 || env.KDFParams.Memory > 131072 ||
		env.KDFParams.Threads < 1 || env.KDFParams.Threads > 8 ||
		env.KDFParams.KeyLen != 32 {
		return nil, ErrDecryptFailed
	}

	salt, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.Salt))
	if err != nil || len(salt) < DefaultSaltLen {
		return nil, ErrDecryptFailed
	}
	nonce, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.Nonce))
	if err != nil {
		return nil, ErrDecryptFailed
	}
	ciphertext, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env.Ciphertext))
	if err != nil || len(ciphertext) == 0 {
		return nil, ErrDecryptFailed
	}

	kdfSem <- struct{}{}
	key := argon2.IDKey([]byte(password), salt, env.KDFParams.Time, env.KDFParams.Memory, env.KDFParams.Threads, env.KDFParams.KeyLen)
	<-kdfSem
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(nonce) != gcm.NonceSize() {
		return nil, ErrDecryptFailed
	}

	plainBytes, err := gcm.Open(nil, nonce, ciphertext, []byte(EncryptedFormatV3))
	if err != nil {
		return nil, ErrDecryptFailed
	}

	var plainMap map[string]any
	if err := json.Unmarshal(plainBytes, &plainMap); err != nil || plainMap == nil {
		return nil, ErrDecryptFailed
	}
	return plainMap, nil
}

// IsEncryptedBytes reports whether raw begins with the MiHub v3 binary AEAD magic header.
func IsEncryptedBytes(raw []byte) bool {
	return len(raw) >= len(BinaryEncryptedMagic) && bytes.HasPrefix(raw, []byte(BinaryEncryptedMagic))
}

// EncryptBytesWithPassword encrypts arbitrary binary bytes (such as .db.gz snapshots) with Argon2id + AES-256-GCM.
func EncryptBytesWithPassword(plaintext []byte, password string) ([]byte, error) {
	if strings.TrimSpace(password) == "" {
		return nil, ErrPasswordRequired
	}
	salt := make([]byte, DefaultSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("生成加密盐失败: %w", err)
	}
	nonce := make([]byte, binaryNonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("生成加密随机数失败: %w", err)
	}

	kdfSem <- struct{}{}
	key := argon2.IDKey([]byte(password), salt, DefaultArgon2Time, DefaultArgon2Mem, DefaultArgon2Thrds, DefaultArgon2Key)
	<-kdfSem

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("初始化加密器失败: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("初始化 GCM 失败: %w", err)
	}

	metaLen := binaryHeaderLen + len(salt) + len(nonce)
	out := make([]byte, metaLen, metaLen+len(plaintext)+gcm.Overhead())
	copy(out[:8], BinaryEncryptedMagic)
	binary.BigEndian.PutUint32(out[8:12], DefaultArgon2Time)
	binary.BigEndian.PutUint32(out[12:16], DefaultArgon2Mem)
	out[16] = DefaultArgon2Thrds
	out[17] = byte(DefaultSaltLen)
	out[18] = byte(binaryNonceLen)
	copy(out[19:19+len(salt)], salt)
	copy(out[19+len(salt):metaLen], nonce)

	// Authenticate the header, KDF params, salt, and nonce as AAD.
	aad := out[:metaLen]
	out = gcm.Seal(out, nonce, plaintext, aad)
	return out, nil
}

// DecryptBytesWithPassword decrypts a binary AEAD blob produced by EncryptBytesWithPassword.
func DecryptBytesWithPassword(ciphertext []byte, password string) ([]byte, error) {
	if !IsEncryptedBytes(ciphertext) || len(ciphertext) < binaryHeaderLen {
		return nil, ErrDecryptFailed
	}
	if strings.TrimSpace(password) == "" {
		return nil, ErrPasswordRequired
	}
	kdfTime := binary.BigEndian.Uint32(ciphertext[8:12])
	kdfMem := binary.BigEndian.Uint32(ciphertext[12:16])
	kdfThrds := ciphertext[16]
	saltLen := int(ciphertext[17])
	nonceLen := int(ciphertext[18])

	if kdfTime < 1 || kdfTime > 10 || kdfMem < 8192 || kdfMem > 131072 || kdfThrds < 1 || kdfThrds > 8 {
		return nil, ErrDecryptFailed
	}
	if saltLen != DefaultSaltLen || nonceLen != binaryNonceLen {
		return nil, ErrDecryptFailed
	}
	metaLen := binaryHeaderLen + saltLen + nonceLen
	if len(ciphertext) < metaLen+16 {
		return nil, ErrDecryptFailed
	}

	salt := ciphertext[binaryHeaderLen : binaryHeaderLen+saltLen]
	nonce := ciphertext[binaryHeaderLen+saltLen : metaLen]
	sealed := ciphertext[metaLen:]
	aad := ciphertext[:metaLen]

	kdfSem <- struct{}{}
	key := argon2.IDKey([]byte(password), salt, kdfTime, kdfMem, kdfThrds, DefaultArgon2Key)
	<-kdfSem

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	plain, err := gcm.Open(nil, nonce, sealed, aad)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plain, nil
}
