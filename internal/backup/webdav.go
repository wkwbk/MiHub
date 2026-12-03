package backup

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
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
	webdavLastCheckedCacheKey  = "mihub_webdav_backup_last_checked"
	maxWebdavSQLiteUploadBytes = 100 * 1024 * 1024
	maxWebdavDownloadBytes     = 100 * 1024 * 1024
)

var hrefElementRe = regexp.MustCompile(`(?is)<[^:>]*:?href[^>]*>([^<]+)</[^:>]*:?href>`)

func parseWebdavConfig(raw map[string]any) WebdavConfig {
	cfg := WebdavConfig{
		RemotePath:       "/MiHub",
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
	if s, ok := raw["endpoint"].(string); ok {
		cfg.Endpoint = strings.TrimSpace(s)
	}
	if s, ok := raw["username"].(string); ok {
		cfg.Username = strings.TrimSpace(s)
	}
	if s, ok := raw["password"].(string); ok {
		cfg.Password = s
	}
	if s, ok := raw["remotePath"].(string); ok && strings.TrimSpace(s) != "" {
		cfg.RemotePath = strings.TrimSpace(s)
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

func hasTraversalSegments(raw string) bool {
	if strings.ContainsRune(raw, '\x00') || strings.Contains(raw, "\\") {
		return true
	}
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "%2e%2e") || strings.Contains(lower, "%5c") {
		return true
	}
	for _, seg := range strings.Split(raw, "/") {
		if strings.TrimSpace(seg) == ".." {
			return true
		}
	}
	return false
}

func normalizeSafeWebdavPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if hasTraversalSegments(trimmed) {
		return "", fmt.Errorf("WebDAV 路径不允许包含 .. 或反斜杠")
	}
	if decoded, err := url.PathUnescape(trimmed); err == nil && hasTraversalSegments(decoded) {
		return "", fmt.Errorf("WebDAV 路径不允许包含 .. 或反斜杠")
	}
	if trimmed == "" {
		return "/", nil
	}
	cleaned := path.Clean("/" + trimmed)
	if hasTraversalSegments(cleaned) {
		return "", fmt.Errorf("WebDAV 路径不允许包含 .. 或反斜杠")
	}
	return cleaned, nil
}

// NormalizeWebdavPath validates and cleans a WebDAV remote path, rejecting path traversal segments.
func NormalizeWebdavPath(raw string) (string, error) {
	return normalizeSafeWebdavPath(raw)
}

func assertSafeWebdavConfig(cfg *WebdavConfig, allowPrivate bool) error {
	if cfg == nil {
		return fmt.Errorf("WebDAV 配置无效")
	}
	if !strings.HasPrefix(strings.ToLower(cfg.Endpoint), "https://") {
		if !allowPrivate || !strings.HasPrefix(strings.ToLower(cfg.Endpoint), "http://") {
			return fmt.Errorf("WebDAV 地址必须使用 https:// 协议")
		}
	}
	if !allowPrivate {
		if _, err := netutil.ValidatePublicNetworkURL(cfg.Endpoint); err != nil {
			return fmt.Errorf("WebDAV 地址不合法: %w", err)
		}
	}
	cleanRemote, err := normalizeSafeWebdavPath(cfg.RemotePath)
	if err != nil {
		return err
	}
	cfg.RemotePath = cleanRemote
	if strings.ContainsAny(cfg.FilenameTemplate, "/\\\x00") || strings.Contains(cfg.FilenameTemplate, "..") {
		return fmt.Errorf("WebDAV 备份文件名模板包含非法路径字符")
	}
	if strings.TrimSpace(cfg.Username) == "" || strings.TrimSpace(cfg.Password) == "" {
		return fmt.Errorf("请填写 WebDAV 用户名和密码")
	}
	return nil
}

func basicAuthHeader(username, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
}

func joinWebdavURL(endpoint, relPath string) string {
	base := strings.TrimRight(endpoint, "/")
	segs := strings.Split(relPath, "/")
	encoded := make([]string, 0, len(segs))
	for _, s := range segs {
		if s == "" {
			continue
		}
		encoded = append(encoded, url.PathEscape(s))
	}
	if len(encoded) == 0 {
		return base + "/"
	}
	return base + "/" + strings.Join(encoded, "/")
}

func formatBackupFilename(tpl string) string {
	if strings.TrimSpace(tpl) == "" {
		tpl = "mihub-backup-{datetime}.json"
	}
	// UTC+8 Shanghai wall clock
	nowCST := time.Now().UTC().Add(8 * time.Hour)
	dt := nowCST.Format("2006-01-02-15-04-05")
	d := nowCST.Format("2006-01-02")
	out := strings.ReplaceAll(tpl, "{datetime}", dt)
	out = strings.ReplaceAll(out, "{date}", d)
	if !strings.HasSuffix(strings.ToLower(out), ".json") {
		out += ".json"
	}
	return out
}

func (s *Service) webdavDo(ctx context.Context, method, targetURL string, cfg WebdavConfig, body []byte, extraHeaders map[string]string) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", basicAuthHeader(cfg.Username, cfg.Password))
	req.Header.Set("User-Agent", "MiHub-WebDAV/1.0")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	return netutil.SafeFetch(ctx, req, netutil.FetchOptions{
		Validator:           netutil.ValidatePublicNetworkURL,
		Timeout:             60 * time.Second,
		MaxRedirects:        3,
		AllowPrivateForTest: s.webdavOpt.AllowPrivateForTest,
		Transport:           s.webdavOpt.Transport,
	})
}

func (s *Service) ensureRemoteDirectory(ctx context.Context, cfg WebdavConfig) error {
	segs := strings.Split(cfg.RemotePath, "/")
	curr := ""
	for _, seg := range segs {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		curr += "/" + seg
		resp, err := s.webdavDo(ctx, "MKCOL", joinWebdavURL(cfg.Endpoint, curr), cfg, nil, nil)
		if err != nil {
			return fmt.Errorf("创建 WebDAV 目录失败: %w", err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK, http.StatusCreated, http.StatusNoContent, http.StatusMethodNotAllowed:
			continue
		default:
			return fmt.Errorf("创建 WebDAV 目录失败: HTTP %d", resp.StatusCode)
		}
	}
	return nil
}

// TestWebdav verifies WebDAV credentials and ensures remote backup directory exists.
func (s *Service) TestWebdav(ctx context.Context, override map[string]any) error {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedWD, _ := settingsMain["webdavBackup"].(map[string]any)
	merged := make(map[string]any)
	for k, v := range savedWD {
		merged[k] = v
	}
	if incoming, ok := override["webdavBackup"].(map[string]any); ok && incoming != nil {
		for k, v := range incoming {
			merged[k] = v
		}
	} else {
		for k, v := range override {
			merged[k] = v
		}
	}
	if pwd, _ := merged["password"].(string); strings.TrimSpace(pwd) == "" && savedWD != nil {
		merged["password"] = savedWD["password"]
	}

	cfg := parseWebdavConfig(merged)
	if err := assertSafeWebdavConfig(&cfg, s.webdavOpt.AllowPrivateForTest); err != nil {
		return err
	}
	return s.ensureRemoteDirectory(ctx, cfg)
}

// ListWebdavBackups runs PROPFIND Depth: 1 and returns backup files sorted newest-first.
func (s *Service) ListWebdavBackups(ctx context.Context) ([]WebdavFileEntry, error) {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedWD, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(savedWD)
	if err := assertSafeWebdavConfig(&cfg, s.webdavOpt.AllowPrivateForTest); err != nil {
		return nil, err
	}
	return s.listWebdavWithConfig(ctx, cfg)
}

func (s *Service) listWebdavWithConfig(ctx context.Context, cfg WebdavConfig) ([]WebdavFileEntry, error) {
	dirPath := cfg.RemotePath
	if strings.TrimSpace(dirPath) == "" {
		dirPath = "/"
	}
	resp, err := s.webdavDo(ctx, "PROPFIND", joinWebdavURL(cfg.Endpoint, dirPath), cfg, nil, map[string]string{
		"Depth": "1",
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("读取 WebDAV 列表失败: HTTP %d", resp.StatusCode)
	}
	rawXML, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}

	epURL, _ := url.Parse(cfg.Endpoint)
	epBasePath := "/"
	if epURL != nil && epURL.Path != "" {
		epBasePath = strings.TrimRight(epURL.Path, "/")
	}

	matches := hrefElementRe.FindAllStringSubmatch(string(rawXML), -1)
	seen := make(map[string]struct{})
	files := make([]WebdavFileEntry, 0)
	namePrefix := backupStaticNamePrefix(cfg.FilenameTemplate)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		rawHref := html.UnescapeString(strings.TrimSpace(m[1]))
		if rawHref == "" {
			continue
		}
		rel := rawHref
		if u, err := url.Parse(rawHref); err == nil {
			if u.IsAbs() && epURL != nil && !strings.EqualFold(u.Host, epURL.Host) {
				continue
			}
			rel = u.Path
		}
		if epBasePath != "/" && epBasePath != "" {
			rel = strings.TrimPrefix(rel, epBasePath)
		}
		if dec, err := url.PathUnescape(rel); err == nil {
			rel = dec
		}
		if !strings.HasPrefix(rel, "/") {
			rel = "/" + rel
		}
		safeRel, safeErr := normalizeSafeWebdavPath(rel)
		if safeErr != nil {
			continue
		}
		rel = safeRel
		kind := r2ObjectKind(rel)
		if kind == "" {
			continue
		}
		base := path.Base(rel)
		if !strings.Contains(base, "mihub-backup-") && !strings.HasPrefix(base, namePrefix) {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		seen[rel] = struct{}{}
		files = append(files, WebdavFileEntry{
			Path: rel,
			Name: base,
			Kind: kind,
		})
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].Name > files[j].Name
	})
	return files, nil
}

func validateWebdavFilePath(rawPath string, allowSQLite bool) (string, string, error) {
	safeFilePath, err := normalizeSafeWebdavPath(rawPath)
	if err != nil {
		return "", "", err
	}
	if safeFilePath == "/" {
		return "", "", fmt.Errorf("WebDAV 备份文件路径无效")
	}
	kind := r2ObjectKind(safeFilePath)
	if kind == "" {
		return "", "", fmt.Errorf("WebDAV 备份文件仅支持 .json 或 .db.gz 格式")
	}
	if kind == "sqlite" && !allowSQLite {
		return "", "", fmt.Errorf("SQLite 热备份（.db.gz）不支持在线 JSON 恢复，请先下载后在服务端替换 mihub.db 文件")
	}
	return safeFilePath, kind, nil
}

func (s *Service) updateWebdavBackupStatus(ctx context.Context, status, msg, remoteFile string) string {
	freshMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	curWD, _ := freshMain["webdavBackup"].(map[string]any)
	if curWD == nil {
		curWD = map[string]any{}
	}
	now := nowISO()
	curWD["lastBackupAt"] = now
	curWD["lastCheckedAt"] = now
	curWD["lastBackupStatus"] = status
	curWD["lastBackupMessage"] = msg
	curWD["lastBackupFile"] = remoteFile
	freshMain["webdavBackup"] = curWD
	_ = s.settings.PutJSON(ctx, repo.SettingsKeyMain, freshMain)
	if s.cache != nil {
		_ = s.cache.PutJSON(ctx, webdavLastCheckedCacheKey, now, nil)
	}
	return now
}

func (s *Service) pruneWebdavBackupsByKind(ctx context.Context, cfg WebdavConfig, kind string) {
	if cfg.RetentionCount <= 0 {
		return
	}
	existing, listErr := s.listWebdavWithConfig(ctx, cfg)
	if listErr != nil {
		return
	}
	filtered := make([]WebdavFileEntry, 0, len(existing))
	for _, entry := range existing {
		if entry.Kind == kind {
			filtered = append(filtered, entry)
		}
	}
	if len(filtered) <= cfg.RetentionCount {
		return
	}
	for _, stale := range filtered[cfg.RetentionCount:] {
		if delResp, delErr := s.webdavDo(ctx, http.MethodDelete, joinWebdavURL(cfg.Endpoint, stale.Path), cfg, nil, nil); delErr == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(delResp.Body, 4096))
			_ = delResp.Body.Close()
		}
	}
}

func (s *Service) uploadWebdavSQLiteSnapshot(ctx context.Context, cfg WebdavConfig) (string, int, error) {
	var buf bytes.Buffer
	if err := s.HotBackupGzip(ctx, &buf); err != nil {
		return "", 0, err
	}
	if buf.Len() > maxWebdavSQLiteUploadBytes {
		return "", 0, fmt.Errorf("SQLite 热备份压缩体积超过 %d MB 上限", maxWebdavSQLiteUploadBytes/(1024*1024))
	}
	filename := formatSQLiteBackupFilename(cfg.FilenameTemplate)
	remoteFile := strings.TrimRight(cfg.RemotePath, "/") + "/" + filename
	if !strings.HasPrefix(remoteFile, "/") {
		remoteFile = "/" + remoteFile
	}
	resp, err := s.webdavDo(ctx, http.MethodPut, joinWebdavURL(cfg.Endpoint, remoteFile), cfg, buf.Bytes(), map[string]string{
		"Content-Type": "application/gzip",
	})
	if err != nil {
		return remoteFile, 0, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return remoteFile, 0, fmt.Errorf("上传 WebDAV SQLite 热备份失败: HTTP %d", resp.StatusCode)
	}
	s.pruneWebdavBackupsByKind(ctx, cfg, "sqlite")
	return remoteFile, buf.Len(), nil
}

// RunWebdavBackup exports data, uploads JSON to WebDAV, enforces retentionCount pruning, and updates backup metadata.
func (s *Service) RunWebdavBackup(ctx context.Context, trigger, scopeOverride string) (map[string]any, error) {
	return s.RunWebdavBackupWithOptions(ctx, trigger, WebdavRunOptions{Scope: scopeOverride})
}

// RunWebdavBackupWithOptions exports data with optional live UI overrides, uploads JSON (and optional SQLite snapshot) to WebDAV,
// enforces retentionCount pruning per file kind, and updates backup metadata.
func (s *Service) RunWebdavBackupWithOptions(ctx context.Context, trigger string, opts WebdavRunOptions) (map[string]any, error) {
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}
	wdMap, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(wdMap)
	if opts.Scope == "dataOnly" || opts.Scope == "dataAndSettings" {
		cfg.BackupScope = opts.Scope
	}
	if opts.IncludeAgentState != nil {
		cfg.IncludeAgentState = *opts.IncludeAgentState
	}
	if opts.IncludeSQLiteBackup != nil {
		cfg.IncludeSQLiteBackup = *opts.IncludeSQLiteBackup
	}
	if err := assertSafeWebdavConfig(&cfg, s.webdavOpt.AllowPrivateForTest); err != nil {
		return nil, err
	}
	if trigger == "" {
		trigger = "manual"
	}

	if err := s.ensureRemoteDirectory(ctx, cfg); err != nil {
		log.Printf("[backup] webdav ensure directory failed: %v", err)
		s.updateWebdavBackupStatus(ctx, "failed", err.Error(), "")
		return nil, err
	}
	incAgent := cfg.IncludeAgentState
	payload, err := s.Export(ctx, ExportOptions{
		Scope:             cfg.BackupScope,
		Trigger:           trigger,
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		log.Printf("[backup] webdav export failed: %v", err)
		s.updateWebdavBackupStatus(ctx, "failed", err.Error(), "")
		return nil, err
	}
	bodyBytes, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		s.updateWebdavBackupStatus(ctx, "failed", err.Error(), "")
		return nil, err
	}

	filename := formatBackupFilename(cfg.FilenameTemplate)
	remoteFile := strings.TrimRight(cfg.RemotePath, "/") + "/" + filename
	if !strings.HasPrefix(remoteFile, "/") {
		remoteFile = "/" + remoteFile
	}

	resp, err := s.webdavDo(ctx, http.MethodPut, joinWebdavURL(cfg.Endpoint, remoteFile), cfg, bodyBytes, map[string]string{
		"Content-Type": "application/json; charset=utf-8",
	})
	if err != nil {
		log.Printf("[backup] webdav upload failed (%s): %v", remoteFile, err)
		s.updateWebdavBackupStatus(ctx, "failed", err.Error(), remoteFile)
		return nil, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("上传 WebDAV 备份失败: HTTP %d", resp.StatusCode)
		log.Printf("[backup] webdav upload HTTP %d (%s)", resp.StatusCode, remoteFile)
		s.updateWebdavBackupStatus(ctx, "failed", err.Error(), remoteFile)
		return nil, err
	}

	s.pruneWebdavBackupsByKind(ctx, cfg, "json")

	var sqliteFile string
	var sqliteSize int
	if cfg.IncludeSQLiteBackup {
		sqliteFile, sqliteSize, err = s.uploadWebdavSQLiteSnapshot(ctx, cfg)
		if err != nil {
			log.Printf("[backup] webdav sqlite upload failed (%s): %v", sqliteFile, err)
			s.updateWebdavBackupStatus(ctx, "failed", err.Error(), remoteFile)
			return nil, err
		}
	}

	msg := fmt.Sprintf("备份已上传到 %s", remoteFile)
	if sqliteFile != "" {
		msg = fmt.Sprintf("备份已上传到 %s（含 SQLite 热备份 %s）", remoteFile, path.Base(sqliteFile))
	}
	s.updateWebdavBackupStatus(ctx, "success", msg, remoteFile)

	out := map[string]any{
		"success":   true,
		"message":   msg,
		"file":      remoteFile,
		"size":      len(bodyBytes),
		"scope":     cfg.BackupScope,
		"timestamp": payload.ExportedAt,
	}
	if payload.AgentBackupStatus != "" {
		out["agentBackupStatus"] = payload.AgentBackupStatus
	}
	if sqliteFile != "" {
		out["sqliteFile"] = sqliteFile
		out["sqliteSize"] = sqliteSize
	}
	return out, nil
}

// RunWebdavSQLiteBackup creates a gzipped SQLite VACUUM INTO snapshot and uploads it directly to WebDAV.
func (s *Service) RunWebdavSQLiteBackup(ctx context.Context, _ string) (map[string]any, error) {
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}
	wdMap, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(wdMap)
	if err := assertSafeWebdavConfig(&cfg, s.webdavOpt.AllowPrivateForTest); err != nil {
		return nil, err
	}
	if err := s.ensureRemoteDirectory(ctx, cfg); err != nil {
		log.Printf("[backup] webdav ensure directory failed: %v", err)
		s.updateWebdavBackupStatus(ctx, "failed", err.Error(), "")
		return nil, err
	}
	remoteFile, size, err := s.uploadWebdavSQLiteSnapshot(ctx, cfg)
	if err != nil {
		log.Printf("[backup] webdav sqlite backup failed (%s): %v", remoteFile, err)
		s.updateWebdavBackupStatus(ctx, "failed", err.Error(), remoteFile)
		return nil, err
	}
	msg := fmt.Sprintf("SQLite 热备份已上传到 %s", remoteFile)
	now := s.updateWebdavBackupStatus(ctx, "success", msg, remoteFile)
	return map[string]any{
		"success":   true,
		"message":   msg,
		"file":      remoteFile,
		"size":      size,
		"kind":      "sqlite",
		"timestamp": now,
	}, nil
}

// DownloadWebdavBackup fetches and parses a JSON backup file from WebDAV.
func (s *Service) DownloadWebdavBackup(ctx context.Context, filePath string) (any, error) {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedWD, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(savedWD)
	if err := assertSafeWebdavConfig(&cfg, s.webdavOpt.AllowPrivateForTest); err != nil {
		return nil, err
	}
	safeFilePath, _, err := validateWebdavFilePath(filePath, false)
	if err != nil {
		return nil, err
	}
	resp, err := s.webdavDo(ctx, http.MethodGet, joinWebdavURL(cfg.Endpoint, safeFilePath), cfg, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载 WebDAV 备份失败: HTTP %d", resp.StatusCode)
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

// DownloadWebdavRaw fetches raw bytes for either a .json or .db.gz backup file from WebDAV.
func (s *Service) DownloadWebdavRaw(ctx context.Context, filePath string) ([]byte, string, string, error) {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedWD, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(savedWD)
	if err := assertSafeWebdavConfig(&cfg, s.webdavOpt.AllowPrivateForTest); err != nil {
		return nil, "", "", err
	}
	safeFilePath, kind, err := validateWebdavFilePath(filePath, true)
	if err != nil {
		return nil, "", "", err
	}
	resp, err := s.webdavDo(ctx, http.MethodGet, joinWebdavURL(cfg.Endpoint, safeFilePath), cfg, nil, nil)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", fmt.Errorf("下载 WebDAV 备份失败: HTTP %d", resp.StatusCode)
	}
	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxWebdavDownloadBytes+1))
	if err != nil {
		return nil, "", "", err
	}
	if len(rawBytes) > maxWebdavDownloadBytes {
		return nil, "", "", fmt.Errorf("WebDAV 备份文件超过 %d MB 下载上限", maxWebdavDownloadBytes/(1024*1024))
	}
	contentType := "application/json; charset=utf-8"
	if kind == "sqlite" {
		contentType = "application/gzip"
	}
	return rawBytes, path.Base(safeFilePath), contentType, nil
}

// DeleteWebdavBackup deletes a backup file (.json or .db.gz) from WebDAV.
func (s *Service) DeleteWebdavBackup(ctx context.Context, filePath string) error {
	settingsMain, _, _ := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	savedWD, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(savedWD)
	if err := assertSafeWebdavConfig(&cfg, s.webdavOpt.AllowPrivateForTest); err != nil {
		return err
	}
	safeFilePath, _, err := validateWebdavFilePath(filePath, true)
	if err != nil {
		return err
	}
	resp, err := s.webdavDo(ctx, http.MethodDelete, joinWebdavURL(cfg.Endpoint, safeFilePath), cfg, nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("删除 WebDAV 备份失败: HTTP %d", resp.StatusCode)
	}
	return nil
}
