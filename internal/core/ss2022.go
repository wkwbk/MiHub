package core

import (
	"fmt"
	"strings"
)

// SS2022ValidationDetails describes key/cipher mismatch or decode failure details.
type SS2022ValidationDetails struct {
	Cipher            string `json:"cipher,omitempty"`
	ExpectedKeyLength int    `json:"expectedKeyLength,omitempty"`
	ActualKeyLength   int    `json:"actualKeyLength,omitempty"`
	SuggestedCipher   string `json:"suggestedCipher,omitempty"`
	Suggestion        string `json:"suggestion,omitempty"`
	Password          string `json:"password,omitempty"`
}

// SS2022ValidationResult represents the validation result for a Shadowsocks 2022 URI.
type SS2022ValidationResult struct {
	Valid   bool                     `json:"valid"`
	Error   string                   `json:"error,omitempty"`
	Details *SS2022ValidationDetails `json:"details,omitempty"`
}

// SS2022FixChanges records cipher changes applied during automatic SS2022 repair.
type SS2022FixChanges struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// SS2022FixResult represents the outcome of attempting to repair an SS2022 URI.
type SS2022FixResult struct {
	Fixed       bool              `json:"fixed"`
	OriginalURL string            `json:"originalUrl"`
	FixedURL    string            `json:"fixedUrl,omitempty"`
	Reason      string            `json:"reason,omitempty"`
	Changes     *SS2022FixChanges `json:"changes,omitempty"`
}

func expectedSS2022KeyLen(cipher string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(cipher)) {
	case "2022-blake3-aes-128-gcm":
		return 16, true
	case "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305":
		return 32, true
	default:
		return 0, false
	}
}

func suggestSS2022Cipher(actualLen int) string {
	switch actualLen {
	case 16:
		return "2022-blake3-aes-128-gcm"
	case 32:
		return "2022-blake3-aes-256-gcm"
	default:
		return ""
	}
}

func parseSSRawUserInfo(rawURL string) (userInfoEncoded string, serverAndRest string, method string, password string, isSIP002 bool, ok bool) {
	trimmed := strings.TrimSpace(rawURL)
	if len(trimmed) < 5 || !strings.EqualFold(trimmed[:5], "ss://") {
		return "", "", "", "", false, false
	}
	body := trimmed[5:]
	at := strings.IndexByte(body, '@')
	if at != -1 {
		userInfoEncoded = body[:at]
		serverAndRest = body[at+1:]
		dec, err := DecodeAtobNormalized(userInfoEncoded)
		if err != nil {
			dec = userInfoEncoded
		}
		col := strings.IndexByte(dec, ':')
		if col == -1 {
			return "", "", "", "", true, false
		}
		return userInfoEncoded, serverAndRest, dec[:col], dec[col+1:], true, true
	}

	// Legacy ss://base64(method:password@host:port)#name
	rest := ""
	if h := strings.IndexByte(body, '#'); h != -1 {
		rest = body[h:]
		body = body[:h]
	}
	dec, err := DecodeAtobNormalized(body)
	if err != nil {
		return "", "", "", "", false, false
	}
	at = strings.IndexByte(dec, '@')
	if at == -1 {
		return "", "", "", "", false, false
	}
	up := dec[:at]
	col := strings.IndexByte(up, ':')
	if col == -1 {
		return "", "", "", "", false, false
	}
	return "", dec[at+1:] + rest, up[:col], up[col+1:], false, true
}

// ValidateSS2022Node validates Shadowsocks 2022 Base64 PSK encoding and key lengths.
func ValidateSS2022Node(rawURL string) SS2022ValidationResult {
	_, _, method, password, _, ok := parseSSRawUserInfo(rawURL)
	if !ok {
		return SS2022ValidationResult{Valid: true}
	}
	expectedLen, isSS2022 := expectedSS2022KeyLen(method)
	if !isSS2022 {
		return SS2022ValidationResult{Valid: true}
	}

	keys := strings.Split(password, ":")
	for _, k := range keys {
		decoded, err := DecodeBase64StrictAtob(k)
		if err != nil {
			preview := k
			if len(preview) > 20 {
				preview = preview[:20]
			}
			preview += "..."
			return SS2022ValidationResult{
				Valid: false,
				Error: fmt.Sprintf("SS 2022 密码不是有效的 Base64: %v", err),
				Details: &SS2022ValidationDetails{
					Cipher:   method,
					Password: preview,
				},
			}
		}
		if len(decoded) != expectedLen {
			suggested := suggestSS2022Cipher(len(decoded))
			suggestion := ""
			if suggested != "" {
				suggestion = fmt.Sprintf("建议使用 %s 加密方式", suggested)
			}
			return SS2022ValidationResult{
				Valid: false,
				Error: "SS 2022 密钥长度不匹配",
				Details: &SS2022ValidationDetails{
					Cipher:            method,
					ExpectedKeyLength: expectedLen,
					ActualKeyLength:   len(decoded),
					SuggestedCipher:   suggested,
					Suggestion:        suggestion,
				},
			}
		}
	}
	return SS2022ValidationResult{Valid: true}
}

// FixSS2022Node attempts to repair SS2022 cipher/key-length mismatches.
func FixSS2022Node(rawURL string) SS2022FixResult {
	validation := ValidateSS2022Node(rawURL)
	if validation.Valid {
		return SS2022FixResult{
			Fixed:       false,
			OriginalURL: rawURL,
			Reason:      "节点配置正确,无需修复",
		}
	}
	if validation.Details == nil || validation.Details.SuggestedCipher == "" {
		return SS2022FixResult{
			Fixed:       false,
			OriginalURL: rawURL,
			Reason:      "无法自动修复",
		}
	}
	_, serverAndRest, method, password, isSIP002, ok := parseSSRawUserInfo(rawURL)
	if !ok {
		return SS2022FixResult{
			Fixed:       false,
			OriginalURL: rawURL,
			Reason:      "无法自动修复",
		}
	}
	nextCipher := validation.Details.SuggestedCipher
	var fixedURL string
	if isSIP002 {
		fixedURL = "ss://" + UTF8ToBase64(nextCipher+":"+password) + "@" + serverAndRest
	} else {
		hostPort := serverAndRest
		frag := ""
		if h := strings.IndexByte(serverAndRest, '#'); h != -1 {
			hostPort = serverAndRest[:h]
			frag = serverAndRest[h:]
		}
		fixedURL = "ss://" + UTF8ToBase64(nextCipher+":"+password+"@"+hostPort) + frag
	}
	return SS2022FixResult{
		Fixed:       true,
		OriginalURL: rawURL,
		FixedURL:    fixedURL,
		Changes: &SS2022FixChanges{
			From:   method,
			To:     nextCipher,
			Reason: validation.Details.Suggestion,
		},
	}
}
