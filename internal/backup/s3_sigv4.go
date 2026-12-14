package backup

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const emptySHA256Hex = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func sha256Hex(data []byte) string {
	if len(data) == 0 {
		return emptySHA256Hex
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func awsPercentEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		isUnreserved := (c >= 'A' && c <= 'Z') ||
			(c >= 'a' && c <= 'z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~'
		if isUnreserved || (!encodeSlash && c == '/') {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func canonicalURI(rawPath string) string {
	if rawPath == "" {
		return "/"
	}
	segs := strings.Split(rawPath, "/")
	encoded := make([]string, len(segs))
	for i, seg := range segs {
		if unescaped, err := url.PathUnescape(seg); err == nil {
			encoded[i] = awsPercentEncode(unescaped, true)
		} else {
			encoded[i] = awsPercentEncode(seg, true)
		}
	}
	out := strings.Join(encoded, "/")
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	return out
}

func canonicalQueryString(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	type kv struct {
		k string
		v string
	}
	pairs := make([]kv, 0, len(q))
	for k, vals := range q {
		ek := awsPercentEncode(k, true)
		if len(vals) == 0 {
			pairs = append(pairs, kv{k: ek, v: ""})
			continue
		}
		for _, v := range vals {
			pairs = append(pairs, kv{k: ek, v: awsPercentEncode(v, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k == pairs[j].k {
			return pairs[i].v < pairs[j].v
		}
		return pairs[i].k < pairs[j].k
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + "=" + p.v
	}
	return strings.Join(parts, "&")
}

func canonicalHostHeader(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := u.Host
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" && strings.HasSuffix(host, ":443") {
		return strings.TrimSuffix(host, ":443")
	}
	if scheme == "http" && strings.HasSuffix(host, ":80") {
		return strings.TrimSuffix(host, ":80")
	}
	return host
}

// signS3Request signs an HTTP request using AWS Signature Version 4 (AWS4-HMAC-SHA256).
func signS3Request(req *http.Request, accessKey, secretKey, region, service string, payload []byte, now time.Time) {
	signS3RequestWithHash(req, accessKey, secretKey, region, service, sha256Hex(payload), now)
}

func signS3RequestWithHash(req *http.Request, accessKey, secretKey, region, service, payloadHash string, now time.Time) {
	if req == nil || req.URL == nil {
		return
	}
	if payloadHash == "" {
		payloadHash = emptySHA256Hex
	}
	utc := now.UTC()
	amzDate := utc.Format("20060102T150405Z")
	dateStamp := utc.Format("20060102")

	hostHeader := canonicalHostHeader(req.URL)
	req.Host = hostHeader
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	headerMap := map[string]string{
		"host":                 strings.TrimSpace(hostHeader),
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if ct := strings.TrimSpace(req.Header.Get("Content-Type")); ct != "" {
		headerMap["content-type"] = ct
	}

	signedNames := make([]string, 0, len(headerMap))
	for k := range headerMap {
		signedNames = append(signedNames, k)
	}
	sort.Strings(signedNames)

	var canonHeaders strings.Builder
	for _, k := range signedNames {
		canonHeaders.WriteString(k)
		canonHeaders.WriteByte(':')
		canonHeaders.WriteString(headerMap[k])
		canonHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(signedNames, ";")

	reqPath := req.URL.EscapedPath()
	if reqPath == "" {
		reqPath = req.URL.Path
	}
	canonReq := strings.Join([]string{
		req.Method,
		canonicalURI(reqPath),
		canonicalQueryString(req.URL.Query()),
		canonHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonReq)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authVal := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey,
		scope,
		signedHeaders,
		signature,
	)
	req.Header.Set("Authorization", authVal)
}

type s3ListObject struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	Size         int64  `xml:"Size"`
}

type s3ListBucketResult struct {
	Contents              []s3ListObject `xml:"Contents"`
	IsTruncated           bool           `xml:"IsTruncated"`
	NextContinuationToken string         `xml:"NextContinuationToken"`
}

type s3ErrorResponse struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func parseS3ListBucketResult(raw []byte) (*s3ListBucketResult, error) {
	var res s3ListBucketResult
	if err := xml.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("解析 R2 对象列表响应失败: %w", err)
	}
	return &res, nil
}

func formatS3Error(action string, statusCode int, body []byte) error {
	var s3Err s3ErrorResponse
	if len(body) > 0 && xml.Unmarshal(body, &s3Err) == nil && strings.TrimSpace(s3Err.Code) != "" {
		code := strings.TrimSpace(s3Err.Code)
		switch code {
		case "NoSuchBucket":
			return fmt.Errorf("%s失败: Bucket 不存在 (NoSuchBucket)", action)
		case "NoSuchKey":
			return fmt.Errorf("%s失败: 远端备份文件不存在 (NoSuchKey)", action)
		case "AccessDenied":
			return fmt.Errorf("%s失败: 权限不足，请检查 R2 API Token 读写权限 (AccessDenied)", action)
		case "InvalidAccessKeyId":
			return fmt.Errorf("%s失败: Access Key ID 无效 (InvalidAccessKeyId)", action)
		case "SignatureDoesNotMatch":
			return fmt.Errorf("%s失败: 签名校验失败，请检查 Secret Access Key 或 Region (SignatureDoesNotMatch)", action)
		case "RequestTimeTooSkewed":
			return fmt.Errorf("%s失败: 服务器时间偏差过大，请同步系统时间 (RequestTimeTooSkewed)", action)
		default:
			if msg := strings.TrimSpace(s3Err.Message); msg != "" {
				return fmt.Errorf("%s失败: %s (%s, HTTP %d)", action, code, msg, statusCode)
			}
			return fmt.Errorf("%s失败: %s (HTTP %d)", action, code, statusCode)
		}
	}
	return fmt.Errorf("%s失败: HTTP %d", action, statusCode)
}
