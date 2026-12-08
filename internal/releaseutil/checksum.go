package releaseutil

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
)

var sha256HexRe = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// IsValidSHA256Hex reports whether s is a 64-character hexadecimal SHA-256 digest.
func IsValidSHA256Hex(s string) bool {
	return sha256HexRe.MatchString(strings.TrimSpace(s))
}

// ParseChecksumsTxt extracts the lowercase 64-char SHA-256 digest for assetName from checksums.txt content.
func ParseChecksumsTxt(content, assetName string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		sum := strings.TrimSpace(fields[0])
		file := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		normFile := strings.ReplaceAll(file, `\`, "/")
		if path.Base(normFile) == assetName && sha256HexRe.MatchString(sum) {
			return strings.ToLower(sum), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("checksums.txt 中未找到 %s 的 SHA-256 摘要", assetName)
}

// ParseDgstSHA256 extracts the lowercase 64-char SHA2-256 digest from an Xray .dgst file.
func ParseDgstSHA256(content string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		lower := strings.ToLower(line)
		if !strings.Contains(lower, "sha2-256") && !strings.Contains(lower, "sha256") {
			continue
		}
		for _, field := range strings.Fields(line) {
			if idx := strings.LastIndexByte(field, '='); idx >= 0 {
				field = field[idx+1:]
			}
			if sha256HexRe.MatchString(field) {
				return strings.ToLower(field), nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf(".dgst 中未找到有效的 SHA2-256 摘要")
}

// VerifyFileSHA256 verifies that the SHA-256 digest of filePath matches expectedHex.
func VerifyFileSHA256(filePath, expectedHex string) error {
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if !sha256HexRe.MatchString(want) {
		return fmt.Errorf("无效的 SHA-256 摘要格式: %q", expectedHex)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, want) {
		return fmt.Errorf("SHA-256 校验失败: got %s, want %s", actual, want)
	}
	return nil
}
