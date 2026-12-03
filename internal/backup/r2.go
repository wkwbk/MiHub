package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	r2LastCheckedCacheKey  = "mihub_r2_backup_last_checked"
	maxR2SQLiteUploadBytes = 100 * 1024 * 1024
	maxR2DownloadBytes     = 100 * 1024 * 1024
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

func backupStaticNamePrefix(tpl string) string {
	trimmed := strings.TrimSpace(tpl)
	if trimmed == "" {
		return "mihub-backup-"
	}
	if idx := strings.Index(trimmed, "{"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if trimmed == "" {
		return "mihub-backup-"
	}
	return trimmed
}

func r2ObjectKind(key string) string {
	lower := strings.ToLower(strings.TrimSpace(key))
	if strings.HasSuffix(lower, ".db.gz") {
		return "sqlite"
	}
	if strings.HasSuffix(lower, ".json") {
		return "json"
	}
	return ""
}

func formatSQLiteBackupFilename(tpl string) string {
	name := formatBackupFilename(tpl)
	if len(name) >= len(".json") && strings.EqualFold(name[len(name)-len(".json"):], ".json") {
		return name[:len(name)-len(".json")] + ".db.gz"
	}
	return name + ".db.gz"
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
	targetURL, err := buildR2ObjectURL(cfg.Endpoint, cfg.Bucket, objectKey, query)
	if err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MiHub-R2/1.0")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	signS3Request(req, cfg.AccessKeyID, cfg.SecretAccessKey, cfg.Region, "s3", body, time.Now().UTC())

	opt := s.effectiveR2TestOptions()
	return netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Validator:           netutil.ValidatePublicNetworkURL,
		Timeout:             60 * time.Second,
		MaxRedirects:        1,
		AllowPrivateForTest: opt.AllowPrivateForTest,
		Transport:           opt.Transport,
	})
}

func (s *Service) validateR2ObjectKeyForAccess(cfg R2Config, rawKey string, allowSQLite bool) (string, string, error) {
	safeKey, err := normalizeSafeR2Key(rawKey)
	if err != nil {
		return "", "", err
	}
	kind := r2ObjectKind(safeKey)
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

// TestR2 verifies R2 credentials, bucket accessibility, and list permission via ListObjectsV2.
func (s *Service) TestR2(ctx context.Context, override map[string]any) error {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedR2, _ := settingsMain["r2Backup"].(map[string]any)
	merged := make(map[string]any)
	for k, v := range savedR2 {
		merged[k] = v
	}
	if incoming, ok := override["r2Backup"].(map[string]any); ok && incoming != nil {
		for k, v := range incoming {
			merged[k] = v
		}
	} else {
		for k, v := range override {
			merged[k] = v
		}
	}
	if sec, _ := merged["secretAccessKey"].(string); strings.TrimSpace(sec) == "" && savedR2 != nil {
		merged["secretAccessKey"] = savedR2["secretAccessKey"]
	}

	opt := s.effectiveR2TestOptions()
	cfg := parseR2Config(merged)
	if err := assertSafeR2Config(&cfg, opt.AllowPrivateForTest); err != nil {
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
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedR2, _ := settingsMain["r2Backup"].(map[string]any)
	cfg := parseR2Config(savedR2)
	opt := s.effectiveR2TestOptions()
	if err := assertSafeR2Config(&cfg, opt.AllowPrivateForTest); err != nil {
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
			kind := r2ObjectKind(safeKey)
			if kind == "" {
				continue
			}
			base := path.Base(safeKey)
			if !strings.Contains(base, "mihub-backup-") && !strings.HasPrefix(base, namePrefix) {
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

func (s *Service) updateR2BackupStatus(ctx context.Context, status, msg, remoteKey string) string {
	freshMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	curR2, _ := freshMain["r2Backup"].(map[string]any)
	if curR2 == nil {
		curR2 = map[string]any{}
	}
	now := nowISO()
	curR2["lastBackupAt"] = now
	curR2["lastCheckedAt"] = now
	curR2["lastBackupStatus"] = status
	curR2["lastBackupMessage"] = msg
	curR2["lastBackupFile"] = remoteKey
	freshMain["r2Backup"] = curR2
	_ = s.settings.PutJSON(ctx, repo.SettingsKeyMain, freshMain)
	if s.cache != nil {
		_ = s.cache.PutJSON(ctx, r2LastCheckedCacheKey, now, nil)
	}
	return now
}

func (s *Service) pruneR2BackupsByKind(ctx context.Context, cfg R2Config, kind string) {
	if cfg.RetentionCount <= 0 {
		return
	}
	existing, listErr := s.listR2WithConfig(ctx, cfg)
	if listErr != nil {
		return
	}
	filtered := make([]R2FileEntry, 0, len(existing))
	for _, entry := range existing {
		if entry.Kind == kind {
			filtered = append(filtered, entry)
		}
	}
	if len(filtered) <= cfg.RetentionCount {
		return
	}
	for _, stale := range filtered[cfg.RetentionCount:] {
		if delResp, delErr := s.r2Do(ctx, http.MethodDelete, stale.Path, nil, cfg, nil, nil); delErr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(delResp.Body, 4096))
			_ = delResp.Body.Close()
		}
	}
}

func (s *Service) uploadR2SQLiteSnapshot(ctx context.Context, cfg R2Config) (string, int, error) {
	var buf bytes.Buffer
	if err := s.HotBackupGzip(ctx, &buf); err != nil {
		return "", 0, err
	}
	if buf.Len() > maxR2SQLiteUploadBytes {
		return "", 0, fmt.Errorf("SQLite 热备份压缩体积超过 %d MB 上限", maxR2SQLiteUploadBytes/(1024*1024))
	}
	filename := formatSQLiteBackupFilename(cfg.FilenameTemplate)
	objectKey := filename
	if cfg.Prefix != "" {
		objectKey = cfg.Prefix + "/" + filename
	}
	resp, err := s.r2Do(ctx, http.MethodPut, objectKey, nil, cfg, buf.Bytes(), map[string]string{
		"Content-Type": "application/gzip",
	})
	if err != nil {
		return objectKey, 0, err
	}
	errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return objectKey, 0, formatS3Error("上传 R2 SQLite 热备份", resp.StatusCode, errBody)
	}
	s.pruneR2BackupsByKind(ctx, cfg, "sqlite")
	return objectKey, buf.Len(), nil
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
	if opts.Scope == "dataOnly" || opts.Scope == "dataAndSettings" {
		cfg.BackupScope = opts.Scope
	}
	if opts.IncludeAgentState != nil {
		cfg.IncludeAgentState = *opts.IncludeAgentState
	}
	if opts.IncludeSQLiteBackup != nil {
		cfg.IncludeSQLiteBackup = *opts.IncludeSQLiteBackup
	}
	opt := s.effectiveR2TestOptions()
	if err := assertSafeR2Config(&cfg, opt.AllowPrivateForTest); err != nil {
		return nil, err
	}
	if trigger == "" {
		trigger = "manual"
	}

	incAgent := cfg.IncludeAgentState
	payload, err := s.Export(ctx, ExportOptions{
		Scope:             cfg.BackupScope,
		Trigger:           trigger,
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		log.Printf("[backup] r2 export failed: %v", err)
		s.updateR2BackupStatus(ctx, "failed", err.Error(), "")
		return nil, err
	}
	bodyBytes, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		s.updateR2BackupStatus(ctx, "failed", err.Error(), "")
		return nil, err
	}

	filename := formatBackupFilename(cfg.FilenameTemplate)
	objectKey := filename
	if cfg.Prefix != "" {
		objectKey = cfg.Prefix + "/" + filename
	}

	resp, err := s.r2Do(ctx, http.MethodPut, objectKey, nil, cfg, bodyBytes, map[string]string{
		"Content-Type": "application/json; charset=utf-8",
	})
	if err != nil {
		log.Printf("[backup] r2 upload failed (%s): %v", objectKey, err)
		s.updateR2BackupStatus(ctx, "failed", err.Error(), objectKey)
		return nil, err
	}
	errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := formatS3Error("上传 R2 备份", resp.StatusCode, errBody)
		log.Printf("[backup] r2 upload HTTP %d (%s): %v", resp.StatusCode, objectKey, err)
		s.updateR2BackupStatus(ctx, "failed", err.Error(), objectKey)
		return nil, err
	}

	s.pruneR2BackupsByKind(ctx, cfg, "json")

	var sqliteKey string
	var sqliteSize int
	if cfg.IncludeSQLiteBackup {
		sqliteKey, sqliteSize, err = s.uploadR2SQLiteSnapshot(ctx, cfg)
		if err != nil {
			log.Printf("[backup] r2 sqlite upload failed (%s): %v", sqliteKey, err)
			s.updateR2BackupStatus(ctx, "failed", err.Error(), objectKey)
			return nil, err
		}
	}

	msg := fmt.Sprintf("备份已上传到 R2: %s", objectKey)
	if sqliteKey != "" {
		msg = fmt.Sprintf("备份已上传到 R2: %s（含 SQLite 热备份 %s）", objectKey, path.Base(sqliteKey))
	}
	s.updateR2BackupStatus(ctx, "success", msg, objectKey)

	out := map[string]any{
		"success":   true,
		"message":   msg,
		"file":      objectKey,
		"size":      len(bodyBytes),
		"scope":     cfg.BackupScope,
		"timestamp": payload.ExportedAt,
	}
	if payload.AgentBackupStatus != "" {
		out["agentBackupStatus"] = payload.AgentBackupStatus
	}
	if sqliteKey != "" {
		out["sqliteFile"] = sqliteKey
		out["sqliteSize"] = sqliteSize
	}
	return out, nil
}

// RunR2SQLiteBackup creates a gzipped SQLite VACUUM INTO snapshot and uploads it directly to R2.
func (s *Service) RunR2SQLiteBackup(ctx context.Context, _ string) (map[string]any, error) {
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}
	r2Map, _ := settingsMain["r2Backup"].(map[string]any)
	cfg := parseR2Config(r2Map)
	opt := s.effectiveR2TestOptions()
	if err := assertSafeR2Config(&cfg, opt.AllowPrivateForTest); err != nil {
		return nil, err
	}

	objectKey, size, err := s.uploadR2SQLiteSnapshot(ctx, cfg)
	if err != nil {
		log.Printf("[backup] r2 sqlite backup failed (%s): %v", objectKey, err)
		s.updateR2BackupStatus(ctx, "failed", err.Error(), objectKey)
		return nil, err
	}
	msg := fmt.Sprintf("SQLite 热备份已上传到 R2: %s", objectKey)
	now := s.updateR2BackupStatus(ctx, "success", msg, objectKey)
	return map[string]any{
		"success":   true,
		"message":   msg,
		"file":      objectKey,
		"size":      size,
		"kind":      "sqlite",
		"timestamp": now,
	}, nil
}

// DownloadR2Backup fetches and parses a JSON backup object from R2.
func (s *Service) DownloadR2Backup(ctx context.Context, objectKey string) (any, error) {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedR2, _ := settingsMain["r2Backup"].(map[string]any)
	cfg := parseR2Config(savedR2)
	opt := s.effectiveR2TestOptions()
	if err := assertSafeR2Config(&cfg, opt.AllowPrivateForTest); err != nil {
		return nil, err
	}
	safeKey, _, err := s.validateR2ObjectKeyForAccess(cfg, objectKey, false)
	if err != nil {
		return nil, err
	}

	resp, err := s.r2Do(ctx, http.MethodGet, safeKey, nil, cfg, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return nil, formatS3Error("下载 R2 备份", resp.StatusCode, errBody)
	}
	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(rawBytes, &out); err != nil {
		return nil, fmt.Errorf("无效的备份文件格式: %w", err)
	}
	return out, nil
}

// DownloadR2Raw fetches raw bytes for either a .json or .db.gz backup object from R2.
func (s *Service) DownloadR2Raw(ctx context.Context, objectKey string) ([]byte, string, string, error) {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedR2, _ := settingsMain["r2Backup"].(map[string]any)
	cfg := parseR2Config(savedR2)
	opt := s.effectiveR2TestOptions()
	if err := assertSafeR2Config(&cfg, opt.AllowPrivateForTest); err != nil {
		return nil, "", "", err
	}
	safeKey, kind, err := s.validateR2ObjectKeyForAccess(cfg, objectKey, true)
	if err != nil {
		return nil, "", "", err
	}

	resp, err := s.r2Do(ctx, http.MethodGet, safeKey, nil, cfg, nil, nil)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return nil, "", "", formatS3Error("下载 R2 备份", resp.StatusCode, errBody)
	}
	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxR2DownloadBytes+1))
	if err != nil {
		return nil, "", "", err
	}
	if len(rawBytes) > maxR2DownloadBytes {
		return nil, "", "", fmt.Errorf("R2 备份文件超过 %d MB 下载上限", maxR2DownloadBytes/(1024*1024))
	}
	contentType := "application/json; charset=utf-8"
	if kind == "sqlite" {
		contentType = "application/gzip"
	}
	return rawBytes, path.Base(safeKey), contentType, nil
}

// DeleteR2Backup deletes a backup object from R2 within the configured prefix.
func (s *Service) DeleteR2Backup(ctx context.Context, objectKey string) error {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedR2, _ := settingsMain["r2Backup"].(map[string]any)
	cfg := parseR2Config(savedR2)
	opt := s.effectiveR2TestOptions()
	if err := assertSafeR2Config(&cfg, opt.AllowPrivateForTest); err != nil {
		return err
	}
	safeKey, _, err := s.validateR2ObjectKeyForAccess(cfg, objectKey, true)
	if err != nil {
		return err
	}

	resp, err := s.r2Do(ctx, http.MethodDelete, safeKey, nil, cfg, nil, nil)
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
