package subscription

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/core"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	DefaultFetchTimeout     = 15 * time.Second
	DefaultAttemptTimeout   = 10 * time.Second
	DefaultMaxSubBodyBytes  = 10 * 1024 * 1024
	DefaultFetchConcurrency = 6
	ShortCacheTTL           = 5 * time.Minute
	DefaultStaleServeTTL    = 1 * time.Hour
	ProtectiveStaleServeTTL = 24 * time.Hour
	SuspiciousDropRatio     = 0.30
	defaultSWRConcurrency   = 6
)

var (
	subBodyErrorPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)failed to fetch remote profile`),
		regexp.MustCompile(`(?i)\bbad request\b`),
		regexp.MustCompile(`(?i)\bforbidden\b`),
		regexp.MustCompile(`(?i)\bunauthori[sz]ed\b`),
		regexp.MustCompile(`(?i)\bnot authorized\b`),
		regexp.MustCompile(`(?i)\bsubscription protection\b`),
		regexp.MustCompile(`(?i)\bstatus\s*[:=]?\s*(400|401|403|404|429|5\d\d)\b`),
		regexp.MustCompile(`(?i)\bhttp\s*(400|401|403|404|429|5\d\d)\b`),
	}
	subBodyStatusRe       = regexp.MustCompile(`(?i)\b(?:status|http)\s*[:=]?\s*(\d{3})\b`)
	subBodyCodeRe         = regexp.MustCompile(`\b(400|401|403|404|429|5\d\d)\b`)
	remainTrafficPatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)剩余流量[：:]\s*([\d.]+)\s*(GB|MB|TB|KB)`),
		regexp.MustCompile(`(?i)Remaining[：:]\s*([\d.]+)\s*(GB|MB|TB|KB)`),
		regexp.MustCompile(`(?i)剩余[：:]\s*([\d.]+)\s*(GB|MB|TB|KB)`),
		regexp.MustCompile(`(?i)Traffic[：:]\s*([\d.]+)\s*(GB|MB|TB|KB)`),
	}
	expirePattern         = regexp.MustCompile(`(?i)(?:套餐到期|到期时间|过期时间|Expire)[：:]\s*(.+)`)
	contentDispUTF8Re     = regexp.MustCompile(`(?i)filename\*=(?:UTF-8''|utf-8'')([^;\r\n]+)`)
	contentDispFilenameRe = regexp.MustCompile(`(?i)filename="?([^";\r\n]+)"?`)
)

// FetchSubscriptionOptions configures upstream subscription fetches.
type FetchSubscriptionOptions struct {
	UserAgent          string
	Timeout            time.Duration
	MaxBodyBytes       int64
	Concurrency        int
	CacheTTL           time.Duration
	StaleTTL           time.Duration
	DisableSWR         bool
	InsecureSkipVerify bool
	ForceRefresh       bool
	PersistRuntime     bool
	AllowPrivate       bool
	Transport          http.RoundTripper
}

// FetchSubscriptionResult captures upstream nodes, metadata, and error state.
type FetchSubscriptionResult struct {
	ID                string
	Name              string
	URL               string
	Success           bool
	Nodes             []string
	NodeIRs           []*core.NodeIR
	RealNodeCount     int
	UserInfo          map[string]int64
	DetectedName      string
	Error             string
	HTTPStatus        int
	FromCache         bool
	StaleRevalidating bool
	ProtectiveCache   bool
	UpdatedAt         string
	AttemptedAt       string
}

// GetProcessedUserAgent resolves the User-Agent string for fetching an upstream subscription.
func GetProcessedUserAgent(baseUA string) string {
	ua := strings.TrimSpace(baseUA)
	if ua == "" {
		return "v2rayN/7.23"
	}
	return ua
}

// BuildFetchProxyURL applies a configured fetchProxy template/prefix to targetURL.
var fetchProxyURLParamRe = regexp.MustCompile(`([?&]url=)$`)

// BuildFetchProxyURL constructs a proxied request URL preserving {url}/{ua} placeholders and ?url= prefix styles.
func BuildFetchProxyURL(fetchProxy, targetURL, userAgent string) string {
	fp := strings.TrimSpace(fetchProxy)
	if fp == "" {
		return targetURL
	}
	if strings.Contains(fp, "{url}") {
		out := strings.ReplaceAll(fp, "{url}", url.QueryEscape(targetURL))
		out = strings.ReplaceAll(out, "{ua}", url.QueryEscape(userAgent))
		return out
	}
	if m := fetchProxyURLParamRe.FindStringIndex(fp); m != nil {
		prefix := fp[:m[0]]
		param := fp[m[0]:m[1]]
		if strings.TrimSpace(userAgent) != "" {
			sep := string(param[0])
			return prefix + sep + "ua=" + url.QueryEscape(strings.TrimSpace(userAgent)) + "&url=" + url.QueryEscape(targetURL)
		}
		return fp + url.QueryEscape(targetURL)
	}
	if strings.Contains(fp, "?url=") || strings.Contains(fp, "&url=") {
		return fp + url.QueryEscape(targetURL)
	}
	return strings.TrimRight(fp, "/") + "/" + strings.TrimLeft(targetURL, "/")
}

// ParseSubscriptionUserInfoHeader parses `upload=...; download=...; total=...; expire=...`.
func ParseSubscriptionUserInfoHeader(raw string) map[string]int64 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	info := make(map[string]int64)
	for _, part := range strings.Split(raw, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(kv[0]))
		valStr := strings.TrimSpace(kv[1])
		switch key {
		case "upload", "download", "total", "expire":
			if f, err := strconv.ParseFloat(valStr, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
				info[key] = int64(math.Round(f))
			}
		}
	}
	if len(info) == 0 {
		return nil
	}
	return info
}

// FormatUserInfoHeader formats aggregated Subscription-Userinfo header value.
func FormatUserInfoHeader(info map[string]int64) string {
	if len(info) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"upload=%d; download=%d; total=%d; expire=%d",
		info["upload"],
		info["download"],
		info["total"],
		info["expire"],
	)
}

// ExtractUserInfoFromNodeIRs extracts remaining traffic or expire date embedded in NodeIR names.
func ExtractUserInfoFromNodeIRs(irs []*core.NodeIR) map[string]int64 {
	if len(irs) == 0 {
		return nil
	}
	var sb strings.Builder
	for _, ir := range irs {
		if ir != nil && ir.Name != "" {
			sb.WriteString(ir.Name)
			sb.WriteByte('\n')
		}
	}
	return extractUserInfoFromText(sb.String())
}

func extractUserInfoFromText(fullText string) map[string]int64 {
	if fullText == "" {
		return nil
	}
	info := make(map[string]int64)
	for _, pat := range remainTrafficPatterns {
		if m := pat.FindStringSubmatch(fullText); len(m) == 3 {
			val, err := strconv.ParseFloat(m[1], 64)
			if err == nil && !math.IsNaN(val) {
				mult := float64(1)
				switch strings.ToUpper(m[2]) {
				case "KB":
					mult = 1024
				case "MB":
					mult = 1024 * 1024
				case "GB":
					mult = 1024 * 1024 * 1024
				case "TB":
					mult = 1024 * 1024 * 1024 * 1024
				}
				info["total"] = int64(math.Round(val * mult))
				info["upload"] = 0
				info["download"] = 0
				break
			}
		}
	}
	if m := expirePattern.FindStringSubmatch(fullText); len(m) == 2 {
		rawExp := strings.TrimSpace(m[1])
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02", time.RFC3339} {
			if t, err := time.Parse(layout, rawExp); err == nil {
				info["expire"] = t.Unix()
				break
			}
		}
	}
	if len(info) == 0 {
		return nil
	}
	return info
}

// ParseProfileTitleHeader extracts subscription name from the Profile-Title response header (supporting base64: prefix).
func ParseProfileTitleHeader(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "base64:") {
		b64 := strings.TrimSpace(trimmed[len("base64:"):])
		if b64 != "" {
			if rawBytes, err := core.Base64ToBytes(b64); err == nil && len(rawBytes) > 0 {
				return strings.TrimSpace(string(rawBytes))
			}
		}
	}
	return trimmed
}

// ParseContentDispositionFilename extracts subscription name from Content-Disposition header.
func ParseContentDispositionFilename(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	if m := contentDispUTF8Re.FindStringSubmatch(raw); len(m) == 2 {
		if dec, err := url.QueryUnescape(strings.TrimSpace(m[1])); err == nil && dec != "" {
			return strings.TrimSpace(dec)
		}
	}
	if m := contentDispFilenameRe.FindStringSubmatch(raw); len(m) == 2 {
		name := strings.TrimSpace(m[1])
		if dec, err := url.QueryUnescape(name); err == nil && dec != "" {
			return strings.TrimSpace(dec)
		}
		return name
	}
	return ""
}

// IsRealProxyNodeIR returns true if ir represents a real proxy node (excludes virtual info / localhost trap nodes).
func IsRealProxyNodeIR(ir *core.NodeIR) bool {
	if ir == nil {
		return false
	}
	if core.IsVirtualInfoNode(ir) || core.IsLocalProxyEndpoint(ir) {
		return false
	}
	return true
}

// NodeIRsToURIs extracts only valid standard share URIs from irs (never emitting fake URIs for raw-only nodes).
func NodeIRsToURIs(irs []*core.NodeIR) []string {
	out := make([]string, 0, len(irs))
	for _, ir := range irs {
		if ir == nil {
			continue
		}
		if u := strings.TrimSpace(ir.SourceURL); u != "" {
			out = append(out, u)
		}
	}
	return out
}

func hydrateNodeIRsFromURLs(urls []string) []*core.NodeIR {
	out := make([]*core.NodeIR, 0, len(urls))
	for _, u := range urls {
		if ir := core.ParseURLToNodeIRRaw(u); ir != nil {
			ir.SourceURL = u
			out = append(out, ir)
		}
	}
	return out
}

func detectSubscriptionBodyError(text string) (int, error) {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) == 0 || len(trimmed) > 2048 {
		return 0, nil
	}
	if strings.Contains(trimmed, "://") || strings.Contains(trimmed, "proxies:") {
		return 0, nil
	}
	for _, pat := range subBodyErrorPatterns {
		if pat.MatchString(trimmed) {
			status := 0
			if m := subBodyStatusRe.FindStringSubmatch(trimmed); len(m) == 2 {
				status, _ = strconv.Atoi(m[1])
			} else if m := subBodyCodeRe.FindStringSubmatch(trimmed); len(m) == 2 {
				status, _ = strconv.Atoi(m[1])
			}
			summary := trimmed
			if len(summary) > 180 {
				summary = summary[:180]
			}
			if status > 0 {
				return status, fmt.Errorf("HTTP %d: %s", status, summary)
			}
			return 502, fmt.Errorf("%s", summary)
		}
	}
	return 0, nil
}

func isRetryableHTTPStatus(code int) bool {
	return code == http.StatusTooManyRequests ||
		code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable ||
		code == http.StatusGatewayTimeout
}

func isRetryableFetchError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, netutil.ErrPrivateIP) {
		return false
	}
	var unknownAuth x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var certInvalid x509.CertificateInvalidError
	if errors.As(err, &unknownAuth) || errors.As(err, &hostnameErr) || errors.As(err, &certInvalid) {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout() || strings.Contains(strings.ToLower(err.Error()), "connection reset")
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "eof")
}

func applyPlusAsSpaceToNodeIRs(irs []*core.NodeIR) {
	for i, ir := range irs {
		if ir != nil && strings.Contains(ir.Name, "+") {
			irs[i] = core.SetNodeIRName(ir, strings.ReplaceAll(ir.Name, "+", " "))
		}
	}
}

// FetchSubscription downloads and extracts nodes and metadata for one remote or local subscription item.
func FetchSubscription(ctx context.Context, sub map[string]any, opts FetchSubscriptionOptions) FetchSubscriptionResult {
	id, _ := sub["id"].(string)
	name, _ := sub["name"].(string)
	rawURL, _ := sub["url"].(string)
	rawURL = strings.TrimSpace(rawURL)

	nowTS := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	res := FetchSubscriptionResult{
		ID:          id,
		Name:        name,
		URL:         rawURL,
		UpdatedAt:   nowTS,
		AttemptedAt: nowTS,
	}

	// Local inline/file subscription (Sub-Store source: local).
	if repo.IsLocalSubscriptionRecord(sub) {
		content, _ := sub["content"].(string)
		if strings.TrimSpace(content) == "" {
			res.Error = "Local subscription content is empty"
			res.HTTPStatus = http.StatusBadRequest
			return res
		}
		irs := core.ExtractNodeIRs(content)
		if len(irs) == 0 {
			res.Error = "No valid nodes found in local subscription content"
			return res
		}
		if plusAsSpace, _ := sub["plusAsSpace"].(bool); plusAsSpace {
			applyPlusAsSpaceToNodeIRs(irs)
		}
		realCount := 0
		for _, ir := range irs {
			if IsRealProxyNodeIR(ir) {
				realCount++
			}
		}
		res.Success = true
		res.NodeIRs = irs
		res.Nodes = NodeIRsToURIs(irs)
		res.RealNodeCount = realCount
		res.UserInfo = ExtractUserInfoFromNodeIRs(irs)
		return res
	}

	if !opts.AllowPrivate {
		if _, err := netutil.ValidatePublicNetworkURL(rawURL); err != nil {
			res.Error = err.Error()
			res.HTTPStatus = http.StatusBadRequest
			return res
		}
	}

	customUA := repo.SanitizeCustomUserAgent(sub["customUserAgent"])
	effectiveUA := customUA
	if effectiveUA == "" {
		baseUA := opts.UserAgent
		if baseUA == "" {
			baseUA = "v2rayN/7.23"
		}
		effectiveUA = GetProcessedUserAgent(baseUA)
	}

	targetFetchURL := rawURL
	if enc, _ := sub["enableNodeCache"].(bool); enc {
		if pu, err := url.Parse(rawURL); err == nil && !pu.Query().Has("_t") {
			q := pu.Query()
			q.Set("_t", strconv.FormatInt(time.Now().UnixMilli(), 10))
			pu.RawQuery = q.Encode()
			targetFetchURL = pu.String()
		}
	}

	reqURL := targetFetchURL
	if fp, _ := sub["fetchProxy"].(string); strings.TrimSpace(fp) != "" {
		reqURL = BuildFetchProxyURL(fp, targetFetchURL, effectiveUA)
		if !opts.AllowPrivate {
			if _, err := netutil.ValidatePublicNetworkURL(reqURL); err != nil {
				res.Error = "invalid fetchProxy URL: " + err.Error()
				res.HTTPStatus = http.StatusBadRequest
				return res
			}
		}
	}

	totalTimeout := opts.Timeout
	if totalTimeout <= 0 {
		totalTimeout = DefaultFetchTimeout
	}
	maxBytes := opts.MaxBodyBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxSubBodyBytes
	}

	budgetCtx, budgetCancel := context.WithTimeout(ctx, totalTimeout)
	defer budgetCancel()
	deadline, _ := budgetCtx.Deadline()

	customHdrs := repo.SanitizeCustomHeaders(sub["customHeaders"])
	var resp *http.Response
	var fetchErr error
	const maxAttempts = 3
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			remaining := time.Until(deadline)
			if budgetCtx.Err() != nil || remaining < 500*time.Millisecond {
				break
			}
			backoff := time.Duration(100*(1<<(attempt-1))) * time.Millisecond
			if resp != nil {
				if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
					if sec, err := strconv.Atoi(ra); err == nil && sec > 0 {
						if d := time.Duration(sec) * time.Second; d > backoff {
							if d > 3*time.Second {
								d = 3 * time.Second
							}
							backoff = d
						}
					}
				}
				_ = resp.Body.Close()
				resp = nil
			}
			if backoff >= remaining-250*time.Millisecond {
				break
			}
			timer := time.NewTimer(backoff)
			select {
			case <-budgetCtx.Done():
				timer.Stop()
				if fetchErr == nil {
					fetchErr = budgetCtx.Err()
				}
				res.Error = fetchErr.Error()
				res.HTTPStatus = http.StatusBadGateway
				return res
			case <-timer.C:
			}
		}

		attemptTimeout := DefaultAttemptTimeout
		if rem := time.Until(deadline); rem > 0 && rem < attemptTimeout {
			attemptTimeout = rem
		}
		if attemptTimeout <= 0 {
			if fetchErr == nil {
				fetchErr = context.DeadlineExceeded
			}
			break
		}

		req, err := http.NewRequestWithContext(budgetCtx, http.MethodGet, reqURL, nil)
		if err != nil {
			res.Error = err.Error()
			res.HTTPStatus = http.StatusBadRequest
			return res
		}
		req.Header.Set("User-Agent", effectiveUA)
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Cache-Control", "no-cache")
		for k, v := range customHdrs {
			req.Header.Set(k, v)
		}

		resp, fetchErr = netutil.SafeFetch(budgetCtx, req, netutil.FetchOptions{
			Validator:          netutil.ValidatePublicNetworkURL,
			MaxRedirects:       3,
			Timeout:            attemptTimeout,
			InsecureSkipVerify: opts.InsecureSkipVerify,
			AllowPrivate:       opts.AllowPrivate,
			Transport:          opts.Transport,
		})
		if fetchErr != nil {
			if !isRetryableFetchError(fetchErr) || budgetCtx.Err() != nil {
				break
			}
			continue
		}
		if isRetryableHTTPStatus(resp.StatusCode) && attempt < maxAttempts-1 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			continue
		}
		break
	}
	if fetchErr != nil {
		res.Error = fetchErr.Error()
		res.HTTPStatus = http.StatusBadGateway
		return res
	}
	defer resp.Body.Close()
	res.HTTPStatus = resp.StatusCode

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		res.Error = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, resp.Status)
		return res
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	if int64(len(bodyBytes)) > maxBytes {
		res.Error = "subscription response exceeds maximum size limit (10MB)"
		res.HTTPStatus = http.StatusRequestEntityTooLarge
		return res
	}
	bodyText := string(bodyBytes)
	if bodyStatus, bodyErr := detectSubscriptionBodyError(bodyText); bodyErr != nil {
		res.Error = bodyErr.Error()
		if bodyStatus > 0 {
			res.HTTPStatus = bodyStatus
		}
		return res
	}

	plusAsSpace, _ := sub["plusAsSpace"].(bool)
	irs := core.ExtractNodeIRs(bodyText)
	if plusAsSpace {
		applyPlusAsSpaceToNodeIRs(irs)
	}
	if len(irs) == 0 {
		res.Error = "No valid nodes returned from subscription"
		return res
	}
	nodes := NodeIRsToURIs(irs)

	realCount := 0
	for _, ir := range irs {
		if IsRealProxyNodeIR(ir) {
			realCount++
		}
	}

	userInfo := ParseSubscriptionUserInfoHeader(resp.Header.Get("Subscription-Userinfo"))
	if userInfo == nil {
		userInfo = ExtractUserInfoFromNodeIRs(irs)
	}
	detectedName := ParseContentDispositionFilename(resp.Header.Get("Content-Disposition"))
	if detectedName == "" {
		detectedName = ParseProfileTitleHeader(resp.Header.Get("Profile-Title"))
	}

	res.Success = true
	res.Nodes = nodes
	res.NodeIRs = irs
	res.RealNodeCount = realCount
	res.UserInfo = userInfo
	res.DetectedName = detectedName
	return res
}

type cachedSubNodesPayload struct {
	Nodes             []string         `json:"nodes"`
	NodeIRs           []*core.NodeIR   `json:"nodeIRs,omitempty"`
	NodeCount         int              `json:"nodeCount"`
	RealNodeCount     int              `json:"realNodeCount"`
	UserInfo          map[string]int64 `json:"userInfo,omitempty"`
	DetectedName      string           `json:"detectedName,omitempty"`
	UpdatedAt         string           `json:"updatedAt"`
	CachedAtMs        int64            `json:"cachedAtMs"`
	FilterFingerprint string           `json:"filterFingerprint,omitempty"`
}

// Fetcher manages instance-scoped singleflight deduplication and bounded SWR background refreshes
// so independent server or test instances never share cancellation or in-flight groups.
type Fetcher struct {
	subFetchGroup      netutil.Singleflight[FetchSubscriptionResult]
	templateFetchGroup netutil.Singleflight[RemoteTemplateResult]
	swrSem             chan struct{}
	swrMu              sync.Mutex
	swrInFlight        map[string]struct{}
	swrActive          int
	swrDone            chan struct{}
	swrParentCtx       context.Context
	swrCancel          context.CancelFunc
}

// NewFetcher constructs an isolated subscription Fetcher with the given SWR concurrency limit.
func NewFetcher(swrConcurrency int) *Fetcher {
	if swrConcurrency <= 0 {
		swrConcurrency = defaultSWRConcurrency
	}
	return &Fetcher{
		swrSem: make(chan struct{}, swrConcurrency),
	}
}

var defaultFetcher = NewFetcher(defaultSWRConcurrency)

// DrainBackgroundRefreshes waits for in-flight SWR background refreshes on f until all finish or ctx expires,
// cancelling only f's remaining background refreshes when ctx is done.
func (f *Fetcher) DrainBackgroundRefreshes(ctx context.Context) {
	if f == nil {
		return
	}
	f.swrMu.Lock()
	done := f.swrDone
	if f.swrActive == 0 || done == nil {
		f.swrMu.Unlock()
		return
	}
	f.swrMu.Unlock()

	if ctx == nil {
		<-done
		return
	}
	select {
	case <-done:
	case <-ctx.Done():
		f.swrMu.Lock()
		cancel := f.swrCancel
		f.swrParentCtx = nil
		f.swrCancel = nil
		f.swrMu.Unlock()
		if cancel != nil {
			cancel()
		}
	}
}

// DrainBackgroundRefreshes waits for in-flight SWR background refreshes on the default fetcher until all finish or ctx expires.
func DrainBackgroundRefreshes(ctx context.Context) {
	defaultFetcher.DrainBackgroundRefreshes(ctx)
}

func computeFilterFingerprint(sub map[string]any) string {
	if sub == nil {
		return ""
	}
	fpPayload := map[string]any{
		"exclude":       sub["exclude"],
		"include":       sub["include"],
		"disabledNodes": sub["disabledNodes"],
		"operators":     sub["operators"],
	}
	b, _ := json.Marshal(fpPayload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func isSuspiciousDrop(sub map[string]any, nextCount int) bool {
	if nextCount <= 0 {
		return true
	}
	prevGood, ok := repo.ToInt64(sub["lastGoodNodeCount"])
	if !ok || prevGood < 10 {
		prevCur, ok2 := repo.ToInt64(sub["nodeCount"])
		if !ok2 || prevCur < 10 {
			return false
		}
		prevGood = prevCur
	}
	return float64(nextCount) < float64(prevGood)*SuspiciousDropRatio
}

func scrubURLForLog(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "<invalid-url>"
	}
	return u.Scheme + "://" + u.Host + u.Path
}

func subNodesL1TTL(enableNodeCache bool, opts FetchSubscriptionOptions) time.Duration {
	if opts.StaleTTL > 0 {
		return opts.StaleTTL
	}
	if enableNodeCache {
		return ProtectiveStaleServeTTL
	}
	return DefaultStaleServeTTL
}

func loadCachedSubNodes(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	id string,
	cacheKey string,
	enableNodeCache bool,
	opts FetchSubscriptionOptions,
) *cachedSubNodesPayload {
	if cacheRepo == nil || id == "" {
		return nil
	}
	memKey := repo.RuntimePrefixSubNodes + id
	if raw, ok := cacheRepo.RuntimeGet(memKey); ok {
		if parsed, ok2 := raw.(*cachedSubNodesPayload); ok2 && parsed != nil && (len(parsed.NodeIRs) > 0 || len(parsed.Nodes) > 0) {
			return parsed
		}
	}
	entry, exists, expired, err := cacheRepo.GetEntryAllowExpired(ctx, cacheKey)
	if err != nil || !exists || entry == nil {
		return nil
	}
	if expired && !enableNodeCache {
		return nil
	}
	var parsed cachedSubNodesPayload
	if json.Unmarshal([]byte(entry.RawValue), &parsed) != nil || (len(parsed.NodeIRs) == 0 && len(parsed.Nodes) == 0) {
		return nil
	}
	if len(parsed.NodeIRs) == 0 && len(parsed.Nodes) > 0 {
		parsed.NodeIRs = hydrateNodeIRsFromURLs(parsed.Nodes)
	}
	ptr := &parsed
	cacheRepo.RuntimeSet(memKey, ptr, subNodesL1TTL(enableNodeCache, opts))
	return ptr
}

func cloneCachedNodes(nodes []string) []string {
	if nodes == nil {
		return nil
	}
	return slices.Clone(nodes)
}

func cloneCachedNodeIRs(irs []*core.NodeIR) []*core.NodeIR {
	if irs == nil {
		return nil
	}
	out := make([]*core.NodeIR, len(irs))
	for i, ir := range irs {
		out[i] = core.CloneNodeIR(ir)
	}
	return out
}

func cachedResultFromPayload(id string, sub map[string]any, cached *cachedSubNodesPayload, staleRevalidating bool) FetchSubscriptionResult {
	name, _ := sub["name"].(string)
	rawURL, _ := sub["url"].(string)
	return FetchSubscriptionResult{
		ID:                id,
		Name:              name,
		URL:               rawURL,
		Success:           true,
		Nodes:             cloneCachedNodes(cached.Nodes),
		NodeIRs:           cloneCachedNodeIRs(cached.NodeIRs),
		RealNodeCount:     cached.RealNodeCount,
		UserInfo:          maps.Clone(cached.UserInfo),
		DetectedName:      cached.DetectedName,
		FromCache:         true,
		StaleRevalidating: staleRevalidating,
		UpdatedAt:         cached.UpdatedAt,
		AttemptedAt:       cached.UpdatedAt,
	}
}

func cloneFetchResult(res FetchSubscriptionResult) FetchSubscriptionResult {
	res.Nodes = cloneCachedNodes(res.Nodes)
	res.NodeIRs = cloneCachedNodeIRs(res.NodeIRs)
	res.UserInfo = maps.Clone(res.UserInfo)
	return res
}

func (f *Fetcher) scheduleSWRRefresh(
	cacheRepo *repo.CacheRepo,
	dataRepo *repo.DataRepo,
	sub map[string]any,
	opts FetchSubscriptionOptions,
	id string,
	enableNodeCache bool,
	cacheKey string,
	curFingerprint string,
	cached *cachedSubNodesPayload,
) {
	if f == nil || id == "" || cacheRepo == nil {
		return
	}
	sfKey := fmt.Sprintf("%p:%s", cacheRepo, cacheKey)

	f.swrMu.Lock()
	if f.swrInFlight == nil {
		f.swrInFlight = make(map[string]struct{})
	}
	if _, exists := f.swrInFlight[sfKey]; exists {
		f.swrMu.Unlock()
		return
	}
	select {
	case f.swrSem <- struct{}{}:
	default:
		f.swrMu.Unlock()
		return
	}
	f.swrInFlight[sfKey] = struct{}{}
	if f.swrParentCtx == nil {
		f.swrParentCtx, f.swrCancel = context.WithCancel(context.Background())
	}
	parentCtx := f.swrParentCtx
	if f.swrActive == 0 {
		f.swrDone = make(chan struct{})
	}
	f.swrActive++
	f.swrMu.Unlock()

	subCopy := maps.Clone(sub)
	go func() {
		defer func() {
			<-f.swrSem
			f.swrMu.Lock()
			delete(f.swrInFlight, sfKey)
			f.swrActive--
			if f.swrActive == 0 && f.swrDone != nil {
				close(f.swrDone)
				f.swrDone = nil
			}
			f.swrMu.Unlock()
		}()
		bgCtx, cancel := context.WithTimeout(parentCtx, 20*time.Second)
		defer cancel()
		_, _, _ = f.subFetchGroup.Do(bgCtx, sfKey, 20*time.Second, func(leaderCtx context.Context) (FetchSubscriptionResult, error) {
			fetchCtx, fetchCancel := context.WithCancel(leaderCtx)
			stopWatch := context.AfterFunc(parentCtx, fetchCancel)
			defer func() {
				stopWatch()
				fetchCancel()
			}()
			return fetchAndPersistSubscription(fetchCtx, cacheRepo, dataRepo, subCopy, opts, id, enableNodeCache, cacheKey, curFingerprint, cached), nil
		})
	}()
}

// ResolveWithCache implements RFC 5861 SWR + L1 parsed cache + protective node caching on f.
func (f *Fetcher) ResolveWithCache(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	dataRepo *repo.DataRepo,
	sub map[string]any,
	opts FetchSubscriptionOptions,
) FetchSubscriptionResult {
	if f == nil {
		f = defaultFetcher
	}
	id, _ := sub["id"].(string)
	enableNodeCache, _ := sub["enableNodeCache"].(bool)
	cacheKey := repo.BuildSubscriptionNodeCacheKey(id)
	curFingerprint := computeFilterFingerprint(sub)

	// Local inline/file subscriptions bypass remote SWR HTTP caching and parse content directly.
	if repo.IsLocalSubscriptionRecord(sub) {
		return resolveLocalSubscription(ctx, dataRepo, sub, opts, id)
	}

	cached := loadCachedSubNodes(ctx, cacheRepo, id, cacheKey, enableNodeCache, opts)
	cacheTTL := opts.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = ShortCacheTTL
	}
	staleTTL := subNodesL1TTL(enableNodeCache, opts)

	if !opts.ForceRefresh && cached != nil {
		ageMs := time.Now().UnixMilli() - cached.CachedAtMs
		if ageMs < cacheTTL.Milliseconds() {
			return cachedResultFromPayload(id, sub, cached, false)
		}
		if !opts.DisableSWR && staleTTL > cacheTTL && ageMs < staleTTL.Milliseconds() {
			f.scheduleSWRRefresh(cacheRepo, dataRepo, sub, opts, id, enableNodeCache, cacheKey, curFingerprint, cached)
			return cachedResultFromPayload(id, sub, cached, true)
		}
	}

	if !opts.ForceRefresh && id != "" {
		sfKey := fmt.Sprintf("%p:%s", cacheRepo, cacheKey)
		res, _, err := f.subFetchGroup.Do(ctx, sfKey, 30*time.Second, func(leaderCtx context.Context) (FetchSubscriptionResult, error) {
			return fetchAndPersistSubscription(leaderCtx, cacheRepo, dataRepo, sub, opts, id, enableNodeCache, cacheKey, curFingerprint, cached), nil
		})
		if err != nil {
			return FetchSubscriptionResult{ID: id, Error: err.Error(), HTTPStatus: http.StatusGatewayTimeout}
		}
		return cloneFetchResult(res)
	}
	return fetchAndPersistSubscription(ctx, cacheRepo, dataRepo, sub, opts, id, enableNodeCache, cacheKey, curFingerprint, cached)
}

// ResolveSubscriptionWithCache implements RFC 5861 SWR + L1 parsed cache + protective node caching using the default fetcher.
func ResolveSubscriptionWithCache(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	dataRepo *repo.DataRepo,
	sub map[string]any,
	opts FetchSubscriptionOptions,
) FetchSubscriptionResult {
	return defaultFetcher.ResolveWithCache(ctx, cacheRepo, dataRepo, sub, opts)
}

func resolveLocalSubscription(
	ctx context.Context,
	dataRepo *repo.DataRepo,
	sub map[string]any,
	opts FetchSubscriptionOptions,
	id string,
) FetchSubscriptionResult {
	res := FetchSubscription(ctx, sub, opts)
	if opts.PersistRuntime && dataRepo != nil && id != "" {
		if res.Success {
			_ = dataRepo.UpdateSubscriptionRuntimeFields(ctx, id, map[string]any{
				"nodeCount":  res.RealNodeCount,
				"userInfo":   res.UserInfo,
				"lastError":  nil,
				"lastUpdate": res.UpdatedAt,
			})
		} else {
			_ = dataRepo.UpdateSubscriptionRuntimeFields(ctx, id, map[string]any{
				"nodeCount":  0,
				"lastError":  res.Error,
				"lastUpdate": res.UpdatedAt,
			})
		}
	}
	return res
}

func fetchAndPersistSubscription(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	dataRepo *repo.DataRepo,
	sub map[string]any,
	opts FetchSubscriptionOptions,
	id string,
	enableNodeCache bool,
	cacheKey string,
	curFingerprint string,
	cached *cachedSubNodesPayload,
) FetchSubscriptionResult {
	l1TTL := subNodesL1TTL(enableNodeCache, opts)

	res := FetchSubscription(ctx, sub, opts)
	filterChanged := cached != nil && cached.FilterFingerprint != "" && curFingerprint != "" && cached.FilterFingerprint != curFingerprint
	suspiciousDrop := enableNodeCache && cached != nil && !filterChanged && isSuspiciousDrop(sub, res.RealNodeCount)
	if res.Success && !suspiciousDrop {
		if cacheRepo != nil && id != "" {
			var expPtr *int64
			if !enableNodeCache {
				expMs := time.Now().Add(l1TTL).UnixMilli()
				expPtr = &expMs
			}
			payload := cachedSubNodesPayload{
				Nodes:             res.Nodes,
				NodeIRs:           res.NodeIRs,
				NodeCount:         len(res.NodeIRs),
				RealNodeCount:     res.RealNodeCount,
				UserInfo:          res.UserInfo,
				DetectedName:      res.DetectedName,
				UpdatedAt:         res.UpdatedAt,
				CachedAtMs:        time.Now().UnixMilli(),
				FilterFingerprint: curFingerprint,
			}
			_ = cacheRepo.PutJSON(ctx, cacheKey, payload, expPtr)
			cacheRepo.RuntimeSet(repo.RuntimePrefixSubNodes+id, &payload, l1TTL)
			cacheRepo.BumpRuntimeEpoch()
		}
		if opts.PersistRuntime && dataRepo != nil && id != "" {
			patch := map[string]any{
				"nodeCount":  res.RealNodeCount,
				"userInfo":   res.UserInfo,
				"lastError":  nil,
				"lastUpdate": res.UpdatedAt,
			}
			if res.RealNodeCount >= 10 {
				patch["lastGoodNodeCount"] = res.RealNodeCount
			}
			if res.DetectedName != "" {
				patch["detectedName"] = res.DetectedName
			}
			_ = dataRepo.UpdateSubscriptionRuntimeFields(ctx, id, patch)
		}
		return cloneFetchResult(res)
	}

	// Protective cache fallback if enabled and cached nodes exist
	if enableNodeCache && cached != nil && (len(cached.NodeIRs) > 0 || len(cached.Nodes) > 0) {
		name, _ := sub["name"].(string)
		rawURL, _ := sub["url"].(string)
		errMsg := res.Error
		if res.Success && errMsg == "" {
			errMsg = fmt.Sprintf("node count dropped suspiciously (%d), served protective cache", res.RealNodeCount)
		}
		attemptAt := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		logging.L(ctx, "api").WarnContext(ctx, "subscription protective cache used", "op", "subscription.protective_cache", "id", id, "url", scrubURLForLog(rawURL), "err", errMsg)
		if opts.PersistRuntime && dataRepo != nil && id != "" {
			_ = dataRepo.UpdateSubscriptionRuntimeFields(ctx, id, map[string]any{
				"lastError":  errMsg,
				"lastUpdate": attemptAt,
			})
		}
		return FetchSubscriptionResult{
			ID:              id,
			Name:            name,
			URL:             rawURL,
			Success:         true,
			Nodes:           cloneCachedNodes(cached.Nodes),
			NodeIRs:         cloneCachedNodeIRs(cached.NodeIRs),
			RealNodeCount:   cached.RealNodeCount,
			UserInfo:        maps.Clone(cached.UserInfo),
			DetectedName:    cached.DetectedName,
			FromCache:       true,
			ProtectiveCache: true,
			Error:           errMsg,
			UpdatedAt:       cached.UpdatedAt,
			AttemptedAt:     attemptAt,
		}
	}

	if !res.Success {
		rawURL, _ := sub["url"].(string)
		logging.L(ctx, "api").WarnContext(ctx, "subscription fetch failed", "op", "subscription.fetch", "id", id, "url", scrubURLForLog(rawURL), "status", res.HTTPStatus, "err", res.Error)
	}

	if opts.PersistRuntime && dataRepo != nil && id != "" {
		patch := map[string]any{
			"lastError":  res.Error,
			"lastUpdate": res.UpdatedAt,
		}
		if !enableNodeCache {
			patch["nodeCount"] = 0
			patch["userInfo"] = nil
		}
		_ = dataRepo.UpdateSubscriptionRuntimeFields(ctx, id, patch)
	}
	return res
}

// FetchConcurrent fetches multiple subscriptions with bounded concurrency (default 6) using f.
func (f *Fetcher) FetchConcurrent(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	dataRepo *repo.DataRepo,
	subs []map[string]any,
	opts FetchSubscriptionOptions,
) []FetchSubscriptionResult {
	if f == nil {
		f = defaultFetcher
	}
	results := make([]FetchSubscriptionResult, len(subs))
	if len(subs) == 0 {
		return results
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = DefaultFetchConcurrency
	}
	if conc > len(subs) {
		conc = len(subs)
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	for i, sub := range subs {
		wg.Add(1)
		go func(idx int, s map[string]any) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				id, _ := s["id"].(string)
				results[idx] = FetchSubscriptionResult{
					ID:    id,
					Error: ctx.Err().Error(),
				}
				return
			}
			defer func() { <-sem }()
			results[idx] = f.ResolveWithCache(ctx, cacheRepo, dataRepo, s, opts)
		}(i, sub)
	}
	wg.Wait()
	return results
}

// FetchSubscriptionsConcurrent fetches multiple subscriptions with bounded concurrency (default 6) using the default fetcher.
func FetchSubscriptionsConcurrent(
	ctx context.Context,
	cacheRepo *repo.CacheRepo,
	dataRepo *repo.DataRepo,
	subs []map[string]any,
	opts FetchSubscriptionOptions,
) []FetchSubscriptionResult {
	return defaultFetcher.FetchConcurrent(ctx, cacheRepo, dataRepo, subs, opts)
}
