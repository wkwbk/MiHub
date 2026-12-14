package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

var (
	r2BucketNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	r2AccountIDRe  = regexp.MustCompile(`^[a-zA-Z0-9_-]{6,64}$`)
)

func parseR2Config(raw map[string]any) R2Config {
	cfg := R2Config{
		Region:           "auto",
		Prefix:           "MiHub",
		FilenameTemplate: "mihub-backup-{datetime}.json",
		BackupScope:      "dataOnly",
		Interval:         "daily",
		RetentionCount:   7,
	}
	if raw == nil {
		return cfg
	}
	if b, ok := raw["enabled"].(bool); ok {
		cfg.Enabled = b
	}
	if s, ok := raw["accountId"].(string); ok {
		cfg.AccountID = strings.TrimSpace(s)
	}
	if s, ok := raw["endpoint"].(string); ok {
		cfg.Endpoint = strings.TrimSpace(s)
	}
	if s, ok := raw["region"].(string); ok && strings.TrimSpace(s) != "" {
		cfg.Region = strings.TrimSpace(s)
	}
	if s, ok := raw["bucket"].(string); ok {
		cfg.Bucket = strings.TrimSpace(s)
	}
	if s, ok := raw["accessKeyId"].(string); ok {
		cfg.AccessKeyID = strings.TrimSpace(s)
	}
	if s, ok := raw["secretAccessKey"].(string); ok {
		cfg.SecretAccessKey = strings.TrimSpace(s)
	}
	if s, ok := raw["prefix"].(string); ok {
		cfg.Prefix = strings.TrimSpace(s)
	}
	if s, ok := raw["filenameTemplate"].(string); ok && strings.TrimSpace(s) != "" {
		cfg.FilenameTemplate = strings.TrimSpace(s)
	}
	if s, ok := raw["backupScope"].(string); ok && s == "dataAndSettings" {
		cfg.BackupScope = "dataAndSettings"
	}
	if b, ok := raw["includeAgentState"].(bool); ok {
		cfg.IncludeAgentState = b
	}
	if b, ok := raw["includeSqliteBackup"].(bool); ok {
		cfg.IncludeSQLiteBackup = b
	}
	if b, ok := raw["autoBackup"].(bool); ok {
		cfg.AutoBackup = b
	}
	if s, ok := raw["interval"].(string); ok && strings.TrimSpace(s) != "" {
		cfg.Interval = strings.TrimSpace(s)
	}
	if n, ok := repo.ToInt64(raw["retentionCount"]); ok && n >= 0 {
		cfg.RetentionCount = int(n)
	}
	return cfg
}

func normalizeSafeR2Prefix(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if hasTraversalSegments(trimmed) {
		return "", fmt.Errorf("R2 存储前缀不允许包含 .. 或反斜杠")
	}
	if decoded, err := url.PathUnescape(trimmed); err == nil && hasTraversalSegments(decoded) {
		return "", fmt.Errorf("R2 存储前缀不允许包含 .. 或反斜杠")
	}
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "" {
		return "", nil
	}
	cleaned := strings.Trim(path.Clean("/"+trimmed), "/")
	if cleaned == "." || cleaned == "" {
		return "", nil
	}
	if hasTraversalSegments(cleaned) {
		return "", fmt.Errorf("R2 存储前缀不允许包含 .. 或反斜杠")
	}
	return cleaned, nil
}

func normalizeSafeR2Key(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasTraversalSegments(trimmed) {
		return "", fmt.Errorf("R2 备份对象路径无效")
	}
	if decoded, err := url.PathUnescape(trimmed); err == nil && hasTraversalSegments(decoded) {
		return "", fmt.Errorf("R2 备份对象路径无效")
	}
	cleaned := strings.TrimLeft(path.Clean("/"+trimmed), "/")
	if cleaned == "" || cleaned == "." || hasTraversalSegments(cleaned) {
		return "", fmt.Errorf("R2 备份对象路径无效")
	}
	return cleaned, nil
}

func assertSafeR2Config(cfg *R2Config, allowPrivate bool) error {
	if cfg == nil {
		return fmt.Errorf("R2 配置无效")
	}
	cfg.Endpoint = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if cfg.Endpoint == "" {
		if cfg.AccountID == "" {
			return fmt.Errorf("请填写 Cloudflare Account ID 或自定义 S3 Endpoint")
		}
		if !r2AccountIDRe.MatchString(cfg.AccountID) {
			return fmt.Errorf("Cloudflare Account ID 格式无效")
		}
		cfg.Endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", cfg.AccountID)
	}
	lowerEP := strings.ToLower(cfg.Endpoint)
	if !strings.HasPrefix(lowerEP, "https://") {
		if !allowPrivate || !strings.HasPrefix(lowerEP, "http://") {
			return fmt.Errorf("R2 Endpoint 必须使用 https:// 协议")
		}
	}
	if !allowPrivate {
		if _, err := netutil.ValidatePublicNetworkURL(cfg.Endpoint); err != nil {
			return fmt.Errorf("R2 Endpoint 不合法: %w", err)
		}
	}
	if !r2BucketNameRe.MatchString(cfg.Bucket) || strings.Contains(cfg.Bucket, "..") {
		return fmt.Errorf("R2 Bucket 名称格式无效")
	}
	cleanPrefix, err := normalizeSafeR2Prefix(cfg.Prefix)
	if err != nil {
		return err
	}
	cfg.Prefix = cleanPrefix
	if strings.ContainsAny(cfg.FilenameTemplate, "/\\\x00") || strings.Contains(cfg.FilenameTemplate, "..") {
		return fmt.Errorf("R2 备份文件名模板包含非法路径字符")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return fmt.Errorf("请填写 R2 Access Key ID 和 Secret Access Key")
	}
	if strings.TrimSpace(cfg.Region) == "" {
		cfg.Region = "auto"
	}
	return nil
}

func buildR2ObjectURL(endpoint, bucket, objectKey string, query url.Values) (string, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil {
		return "", fmt.Errorf("R2 Endpoint 格式无效: %w", err)
	}
	basePath := strings.TrimRight(u.Path, "/")
	parts := []string{url.PathEscape(bucket)}
	if objectKey != "" {
		for _, seg := range strings.Split(strings.TrimLeft(objectKey, "/"), "/") {
			if seg == "" {
				continue
			}
			parts = append(parts, url.PathEscape(seg))
		}
	}
	u.Path = basePath + "/" + strings.Join(parts, "/")
	u.RawPath = ""
	if len(query) > 0 {
		u.RawQuery = canonicalQueryString(query)
	} else {
		u.RawQuery = ""
	}
	return u.String(), nil
}

func (s *Service) r2Do(
	ctx context.Context,
	method string,
	objectKey string,
	query url.Values,
	cfg R2Config,
	body []byte,
	extraHeaders map[string]string,
) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	return s.r2DoStream(ctx, method, objectKey, query, cfg, reader, int64(len(body)), sha256Hex(body), extraHeaders)
}

func (s *Service) r2DoStream(
	ctx context.Context,
	method string,
	objectKey string,
	query url.Values,
	cfg R2Config,
	body io.Reader,
	contentLength int64,
	payloadHash string,
	extraHeaders map[string]string,
) (*http.Response, error) {
	targetURL, err := buildR2ObjectURL(cfg.Endpoint, cfg.Bucket, objectKey, query)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return nil, err
	}
	if body != nil && contentLength >= 0 {
		req.ContentLength = contentLength
	}
	req.Header.Set("User-Agent", "MiHub-R2/1.0")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	signS3RequestWithHash(req, cfg.AccessKeyID, cfg.SecretAccessKey, cfg.Region, "s3", payloadHash, time.Now().UTC())

	policy := s.getOutboundPolicy()
	return netutil.SafeFetch(ctx, req, policy.ApplyToFetch(netutil.FetchOptions{
		Validator:    netutil.ValidatePublicNetworkURL,
		Timeout:      60 * time.Second,
		MaxRedirects: 1,
	}))
}

func (s *Service) validateR2ObjectKeyForAccess(cfg R2Config, rawKey string, allowSQLite bool) (string, string, error) {
	safeKey, err := normalizeSafeR2Key(rawKey)
	if err != nil {
		return "", "", err
	}
	kind := backupObjectKind(safeKey)
	if kind == "" {
		return "", "", fmt.Errorf("R2 备份文件仅支持 .json 或 .db.gz 格式")
	}
	if kind == "sqlite" && !allowSQLite {
		return "", "", fmt.Errorf("SQLite 热备份（.db.gz）不支持在线 JSON 恢复，请先下载后在服务端替换 mihub.db 文件")
	}
	if cfg.Prefix != "" && safeKey != cfg.Prefix && !strings.HasPrefix(safeKey, cfg.Prefix+"/") {
		return "", "", fmt.Errorf("R2 备份文件路径超出配置的存储前缀范围")
	}
	return safeKey, kind, nil
}

func (s *Service) loadR2Config(ctx context.Context) (R2Config, error) {
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return R2Config{}, err
	}
	r2Map, _ := settingsMain["r2Backup"].(map[string]any)
	cfg := parseR2Config(r2Map)
	if err := assertSafeR2Config(&cfg, s.getOutboundPolicy().AllowPrivate); err != nil {
		return R2Config{}, err
	}
	return cfg, nil
}

// TestR2 verifies R2 credentials, bucket accessibility, and list permission via ListObjectsV2.
func (s *Service) TestR2(ctx context.Context, override map[string]any) error {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedR2, _ := settingsMain["r2Backup"].(map[string]any)
	merged := mergeRemoteConfigMap(savedR2, override, "r2Backup", "secretAccessKey")

	cfg := parseR2Config(merged)
	if err := assertSafeR2Config(&cfg, s.getOutboundPolicy().AllowPrivate); err != nil {
		return err
	}

	q := url.Values{
		"list-type": {"2"},
		"max-keys":  {"1"},
	}
	if cfg.Prefix != "" {
		q.Set("prefix", cfg.Prefix+"/")
	}
	resp, err := s.r2Do(ctx, http.MethodGet, "", q, cfg, nil, nil)
	if err != nil {
		return fmt.Errorf("连接 R2 失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return formatS3Error("R2 连接测试", resp.StatusCode, body)
	}
	if _, err := parseS3ListBucketResult(body); err != nil {
		return err
	}
	return nil
}

// ListR2Backups lists backup objects in R2 sorted newest-first.
func (s *Service) ListR2Backups(ctx context.Context) ([]R2FileEntry, error) {
	cfg, err := s.loadR2Config(ctx)
	if err != nil {
		return nil, err
	}
	return s.listR2WithConfig(ctx, cfg)
}

func (s *Service) listR2WithConfig(ctx context.Context, cfg R2Config) ([]R2FileEntry, error) {
	const maxPages = 10
	seen := make(map[string]struct{})
	files := make([]R2FileEntry, 0)
	continuation := ""
	namePrefix := backupStaticNamePrefix(cfg.FilenameTemplate)

	for page := 0; page < maxPages; page++ {
		q := url.Values{
			"list-type": {"2"},
			"max-keys":  {"1000"},
		}
		if cfg.Prefix != "" {
			q.Set("prefix", cfg.Prefix+"/")
		}
		if continuation != "" {
			q.Set("continuation-token", continuation)
		}

		resp, err := s.r2Do(ctx, http.MethodGet, "", q, cfg, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("读取 R2 列表失败: %w", err)
		}
		rawXML, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, formatS3Error("读取 R2 列表", resp.StatusCode, rawXML)
		}

		parsed, err := parseS3ListBucketResult(rawXML)
		if err != nil {
			return nil, err
		}

		for _, obj := range parsed.Contents {
			safeKey, safeErr := normalizeSafeR2Key(obj.Key)
			if safeErr != nil {
				continue
			}
			kind := backupObjectKind(safeKey)
			if kind == "" {
				continue
			}
			base := path.Base(safeKey)
			if !isManagedBackupFilename(base, namePrefix) {
				continue
			}
			if _, dup := seen[safeKey]; dup {
				continue
			}
			seen[safeKey] = struct{}{}
			files = append(files, R2FileEntry{
				Path:         safeKey,
				Name:         base,
				Kind:         kind,
				Size:         obj.Size,
				LastModified: strings.TrimSpace(obj.LastModified),
			})
		}

		if !parsed.IsTruncated || strings.TrimSpace(parsed.NextContinuationToken) == "" {
			break
		}
		continuation = strings.TrimSpace(parsed.NextContinuationToken)
	}

	sort.Slice(files, func(i, j int) bool {
		if files[i].LastModified != files[j].LastModified {
			return files[i].LastModified > files[j].LastModified
		}
		return files[i].Name > files[j].Name
	})
	return files, nil
}

type r2Backend struct {
	s   *Service
	cfg R2Config
}

func (b r2Backend) meta() remoteMeta {
	return remoteMeta{
		logLabel:            "r2",
		displayLabel:        "R2",
		targetPrefix:        "R2: ",
		settingsKey:         "r2Backup",
		cacheKey:            repo.CacheKeyR2LastChecked,
		backupScope:         b.cfg.BackupScope,
		filenameTemplate:    b.cfg.FilenameTemplate,
		includeAgentState:   b.cfg.IncludeAgentState,
		includeSQLiteBackup: b.cfg.IncludeSQLiteBackup,
		retentionCount:      b.cfg.RetentionCount,
	}
}

func (b r2Backend) prepare(context.Context) error { return nil }

func (b r2Backend) buildPath(filename string) string {
	if b.cfg.Prefix != "" {
		return b.cfg.Prefix + "/" + filename
	}
	return filename
}

func (b r2Backend) validatePath(rawPath string, allowSQLite bool) (string, string, error) {
	return b.s.validateR2ObjectKeyForAccess(b.cfg, rawPath, allowSQLite)
}

func (b r2Backend) listRefs(ctx context.Context) ([]remoteFileRef, error) {
	entries, err := b.s.listR2WithConfig(ctx, b.cfg)
	if err != nil {
		return nil, err
	}
	refs := make([]remoteFileRef, len(entries))
	for i, entry := range entries {
		refs[i] = remoteFileRef{Path: entry.Path, Kind: entry.Kind}
	}
	return refs, nil
}

func consumeR2PutResp(resp *http.Response, opLabel string) error {
	errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return formatS3Error(opLabel, resp.StatusCode, errBody)
	}
	return nil
}

func (b r2Backend) put(ctx context.Context, remotePath string, body []byte, contentType, opLabel string) error {
	resp, err := b.s.r2Do(ctx, http.MethodPut, remotePath, nil, b.cfg, body, map[string]string{
		"Content-Type": contentType,
	})
	if err != nil {
		return err
	}
	return consumeR2PutResp(resp, opLabel)
}

func (b r2Backend) putFile(ctx context.Context, remotePath, localPath, contentType, opLabel string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	payloadHash := emptySHA256Hex
	if size > 0 {
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		payloadHash = hex.EncodeToString(h.Sum(nil))
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}

	resp, err := b.s.r2DoStream(ctx, http.MethodPut, remotePath, nil, b.cfg, f, size, payloadHash, map[string]string{
		"Content-Type": contentType,
	})
	if err != nil {
		return err
	}
	return consumeR2PutResp(resp, opLabel)
}

func (b r2Backend) get(ctx context.Context, remotePath string, maxBytes int64) ([]byte, error) {
	resp, err := b.s.r2Do(ctx, http.MethodGet, remotePath, nil, b.cfg, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return nil, formatS3Error("下载 R2 备份", resp.StatusCode, errBody)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func (b r2Backend) delete(ctx context.Context, remotePath string) error {
	resp, err := b.s.r2Do(ctx, http.MethodDelete, remotePath, nil, b.cfg, nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return formatS3Error("删除 R2 备份", resp.StatusCode, errBody)
	}
	return nil
}

// RunR2Backup exports data, uploads JSON to R2, enforces retentionCount pruning, and updates backup metadata.
func (s *Service) RunR2Backup(ctx context.Context, trigger, scopeOverride string) (map[string]any, error) {
	return s.RunR2BackupWithOptions(ctx, trigger, R2RunOptions{Scope: scopeOverride})
}

// RunR2BackupWithOptions exports data with optional live UI overrides, uploads JSON (and optional SQLite snapshot) to R2,
// enforces retentionCount pruning per file kind, and updates backup metadata.
func (s *Service) RunR2BackupWithOptions(ctx context.Context, trigger string, opts R2RunOptions) (map[string]any, error) {
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}
	r2Map, _ := settingsMain["r2Backup"].(map[string]any)
	cfg := parseR2Config(r2Map)
	applyRemoteRunOptions(&cfg.BackupScope, &cfg.IncludeAgentState, &cfg.IncludeSQLiteBackup, opts)
	if err := assertSafeR2Config(&cfg, s.getOutboundPolicy().AllowPrivate); err != nil {
		return nil, err
	}
	return s.runRemoteBackup(ctx, r2Backend{s: s, cfg: cfg}, trigger)
}

// RunR2SQLiteBackup creates a gzipped SQLite VACUUM INTO snapshot and uploads it directly to R2.
func (s *Service) RunR2SQLiteBackup(ctx context.Context, _ string) (map[string]any, error) {
	cfg, err := s.loadR2Config(ctx)
	if err != nil {
		return nil, err
	}
	return s.runRemoteSQLiteBackup(ctx, r2Backend{s: s, cfg: cfg})
}

// DownloadR2Backup fetches and parses a JSON backup object from R2.
func (s *Service) DownloadR2Backup(ctx context.Context, objectKey string) (any, error) {
	cfg, err := s.loadR2Config(ctx)
	if err != nil {
		return nil, err
	}
	return s.downloadRemoteBackup(ctx, r2Backend{s: s, cfg: cfg}, objectKey)
}

// DownloadR2Raw fetches raw bytes for either a .json or .db.gz backup object from R2.
func (s *Service) DownloadR2Raw(ctx context.Context, objectKey string) ([]byte, string, string, error) {
	cfg, err := s.loadR2Config(ctx)
	if err != nil {
		return nil, "", "", err
	}
	return s.downloadRemoteRaw(ctx, r2Backend{s: s, cfg: cfg}, objectKey)
}

// DeleteR2Backup deletes a backup object from R2 within the configured prefix.
func (s *Service) DeleteR2Backup(ctx context.Context, objectKey string) error {
	cfg, err := s.loadR2Config(ctx)
	if err != nil {
		return err
	}
	return s.deleteRemoteBackup(ctx, r2Backend{s: s, cfg: cfg}, objectKey)
}
