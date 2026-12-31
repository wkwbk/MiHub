package backup

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

const webdavPropfindBody = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>`

type webdavMultistatus struct {
	Responses []webdavResponse `xml:"response"`
}

type webdavResponse struct {
	Href      string           `xml:"href"`
	Propstats []webdavPropstat `xml:"propstat"`
}

type webdavPropstat struct {
	Status string     `xml:"status"`
	Prop   webdavProp `xml:"prop"`
}

type webdavProp struct {
	ResourceType     webdavResourceType `xml:"resourcetype"`
	GetContentLength string             `xml:"getcontentlength"`
	GetLastModified  string             `xml:"getlastmodified"`
}

type webdavResourceType struct {
	Collection *struct{} `xml:"collection"`
}

func parseWebdavLastModified(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if t, err := http.ParseTime(s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, time.RFC1123Z, time.RFC1123} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}

func parseWebdavConfig(raw map[string]any) WebdavConfig {
	common := parseCommonRemoteBackupConfig(raw)
	cfg := WebdavConfig{
		Enabled:             common.Enabled,
		Endpoint:            common.Endpoint,
		EncryptionPassword:  common.EncryptionPassword,
		RemotePath:          "/MiHub",
		FilenameTemplate:    common.FilenameTemplate,
		BackupScope:         common.BackupScope,
		IncludeAgentState:   common.IncludeAgentState,
		IncludeSQLiteBackup: common.IncludeSQLiteBackup,
		AutoBackup:          common.AutoBackup,
		Interval:            common.Interval,
		RetentionCount:      common.RetentionCount,
	}
	if raw == nil {
		return cfg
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
	return cfg
}

func normalizeSafeWebdavPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if validatePathSegments(trimmed) != nil {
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

func (s *Service) webdavDo(ctx context.Context, method, targetURL string, cfg WebdavConfig, body []byte, extraHeaders map[string]string) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	return s.webdavDoStream(ctx, method, targetURL, cfg, r, int64(len(body)), extraHeaders)
}

func (s *Service) webdavDoStream(ctx context.Context, method, targetURL string, cfg WebdavConfig, body io.Reader, contentLength int64, extraHeaders map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return nil, err
	}
	if body != nil && contentLength >= 0 {
		req.ContentLength = contentLength
	}
	req.Header.Set("Authorization", basicAuthHeader(cfg.Username, cfg.Password))
	req.Header.Set("User-Agent", "MiHub-WebDAV/1.0")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	policy := s.getOutboundPolicy()
	return netutil.SafeFetch(ctx, req, policy.ApplyToFetch(netutil.FetchOptions{
		Validator:    netutil.ValidatePublicNetworkURL,
		Timeout:      60 * time.Second,
		MaxRedirects: 3,
	}))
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
	merged := mergeRemoteConfigMap(savedWD, override, "webdavBackup", "password", "encryptionPassword")

	cfg := parseWebdavConfig(merged)
	if err := assertSafeWebdavConfig(&cfg, s.getOutboundPolicy().AllowPrivate); err != nil {
		return err
	}
	return s.ensureRemoteDirectory(ctx, cfg)
}

// ListWebdavBackups runs PROPFIND Depth: 1 and returns backup files sorted newest-first.
func (s *Service) ListWebdavBackups(ctx context.Context) ([]WebdavFileEntry, error) {
	cfg, err := s.loadWebdavConfig(ctx)
	if err != nil {
		return nil, err
	}
	return s.listWebdavWithConfig(ctx, cfg)
}

func (s *Service) loadWebdavConfig(ctx context.Context) (WebdavConfig, error) {
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return WebdavConfig{}, err
	}
	wdMap, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(wdMap)
	if err := assertSafeWebdavConfig(&cfg, s.getOutboundPolicy().AllowPrivate); err != nil {
		return WebdavConfig{}, err
	}
	return cfg, nil
}

func (s *Service) listWebdavWithConfig(ctx context.Context, cfg WebdavConfig) ([]WebdavFileEntry, error) {
	dirPath := cfg.RemotePath
	if strings.TrimSpace(dirPath) == "" {
		dirPath = "/"
	}
	resp, err := s.webdavDo(ctx, "PROPFIND", joinWebdavURL(cfg.Endpoint, dirPath), cfg, []byte(webdavPropfindBody), map[string]string{
		"Depth":        "1",
		"Content-Type": "application/xml; charset=utf-8",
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

	var ms webdavMultistatus
	if err := xml.Unmarshal(rawXML, &ms); err != nil {
		return nil, fmt.Errorf("解析 WebDAV 响应 XML 失败: %w", err)
	}

	epURL, _ := url.Parse(cfg.Endpoint)
	epBasePath := "/"
	if epURL != nil && epURL.Path != "" {
		epBasePath = strings.TrimRight(epURL.Path, "/")
	}

	seen := make(map[string]struct{})
	files := make([]WebdavFileEntry, 0, len(ms.Responses))
	namePrefix := backupStaticNamePrefix(cfg.FilenameTemplate)
	for _, item := range ms.Responses {
		isCollection := false
		var fileSize int64
		var lastModified string
		for _, ps := range item.Propstats {
			st := strings.TrimSpace(ps.Status)
			if st != "" && !strings.Contains(st, " 200") {
				continue
			}
			if ps.Prop.ResourceType.Collection != nil {
				isCollection = true
			}
			if lenStr := strings.TrimSpace(ps.Prop.GetContentLength); lenStr != "" {
				if parsed, parseErr := strconv.ParseInt(lenStr, 10, 64); parseErr == nil && parsed >= 0 {
					fileSize = parsed
				}
			}
			if modStr := strings.TrimSpace(ps.Prop.GetLastModified); modStr != "" {
				if parsed := parseWebdavLastModified(modStr); parsed != "" {
					lastModified = parsed
				}
			}
		}
		if isCollection {
			continue
		}

		rawHref := strings.TrimSpace(item.Href)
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
		kind := backupObjectKind(rel)
		if kind == "" {
			continue
		}
		base := path.Base(rel)
		if !isManagedBackupFilename(base, namePrefix) {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		seen[rel] = struct{}{}
		files = append(files, WebdavFileEntry{
			Path:         rel,
			Name:         base,
			Kind:         kind,
			Size:         fileSize,
			LastModified: lastModified,
		})
	}
	slices.SortFunc(files, func(a, b WebdavFileEntry) int {
		if c := cmp.Compare(b.LastModified, a.LastModified); c != 0 {
			return c
		}
		return cmp.Compare(b.Name, a.Name)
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
	kind := backupObjectKind(safeFilePath)
	if kind == "" {
		return "", "", fmt.Errorf("WebDAV 备份文件仅支持 .json、.db.gz 或 .db.gz.enc 格式")
	}
	if kind == "sqlite" && !allowSQLite {
		return "", "", fmt.Errorf("SQLite 热备份（.db.gz / .db.gz.enc）不支持在线 JSON 恢复，请先下载并在本地解密后在服务端替换 mihub.db 文件")
	}
	return safeFilePath, kind, nil
}

type webdavBackend struct {
	s   *Service
	cfg WebdavConfig
}

func (b webdavBackend) meta() remoteMeta {
	return remoteMeta{
		logLabel:            "webdav",
		displayLabel:        "WebDAV",
		settingsKey:         "webdavBackup",
		backupScope:         b.cfg.BackupScope,
		filenameTemplate:    b.cfg.FilenameTemplate,
		includeAgentState:   b.cfg.IncludeAgentState,
		includeSQLiteBackup: b.cfg.IncludeSQLiteBackup,
		retentionCount:      b.cfg.RetentionCount,
		encryptionPassword:  b.cfg.EncryptionPassword,
	}
}

func (b webdavBackend) prepare(ctx context.Context) error {
	return b.s.ensureRemoteDirectory(ctx, b.cfg)
}

func (b webdavBackend) buildPath(filename string) string {
	remoteFile := strings.TrimRight(b.cfg.RemotePath, "/") + "/" + filename
	if !strings.HasPrefix(remoteFile, "/") {
		remoteFile = "/" + remoteFile
	}
	return remoteFile
}

func (b webdavBackend) validatePath(rawPath string, allowSQLite bool) (string, string, error) {
	return validateWebdavFilePath(rawPath, allowSQLite)
}

func (b webdavBackend) listRefs(ctx context.Context) ([]remoteFileRef, error) {
	entries, err := b.s.listWebdavWithConfig(ctx, b.cfg)
	if err != nil {
		return nil, err
	}
	refs := make([]remoteFileRef, len(entries))
	for i, entry := range entries {
		refs[i] = remoteFileRef{Path: entry.Path, Kind: entry.Kind}
	}
	return refs, nil
}

func consumeWebdavPutResp(resp *http.Response, opLabel string) error {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s失败: HTTP %d", opLabel, resp.StatusCode)
	}
	return nil
}

func (b webdavBackend) put(ctx context.Context, remotePath string, body []byte, contentType, opLabel string) error {
	resp, err := b.s.webdavDo(ctx, http.MethodPut, joinWebdavURL(b.cfg.Endpoint, remotePath), b.cfg, body, map[string]string{
		"Content-Type": contentType,
	})
	if err != nil {
		return err
	}
	return consumeWebdavPutResp(resp, opLabel)
}

func (b webdavBackend) putFile(ctx context.Context, remotePath, localPath, contentType, opLabel string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	resp, err := b.s.webdavDoStream(ctx, http.MethodPut, joinWebdavURL(b.cfg.Endpoint, remotePath), b.cfg, f, info.Size(), map[string]string{
		"Content-Type": contentType,
	})
	if err != nil {
		return err
	}
	return consumeWebdavPutResp(resp, opLabel)
}

func (b webdavBackend) get(ctx context.Context, remotePath string, maxBytes int64) ([]byte, error) {
	resp, err := b.s.webdavDo(ctx, http.MethodGet, joinWebdavURL(b.cfg.Endpoint, remotePath), b.cfg, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载 WebDAV 备份失败: HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

func (b webdavBackend) delete(ctx context.Context, remotePath string) error {
	resp, err := b.s.webdavDo(ctx, http.MethodDelete, joinWebdavURL(b.cfg.Endpoint, remotePath), b.cfg, nil, nil)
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

// RunWebdavBackup exports data, uploads JSON to WebDAV, enforces retentionCount pruning, and updates backup metadata.
func (s *Service) RunWebdavBackup(ctx context.Context, trigger, scopeOverride string) (map[string]any, error) {
	return s.RunWebdavBackupWithOptions(ctx, trigger, RemoteRunOptions{Scope: scopeOverride})
}

// RunWebdavBackupWithOptions exports data with optional live UI overrides, uploads JSON (and optional SQLite snapshot) to WebDAV,
// enforces retentionCount pruning per file kind, and updates backup metadata.
func (s *Service) RunWebdavBackupWithOptions(ctx context.Context, trigger string, opts RemoteRunOptions) (map[string]any, error) {
	settingsMain, _, err := s.settings.GetMap(ctx, repo.SettingsKeyMain)
	if err != nil {
		return nil, err
	}
	wdMap, _ := settingsMain["webdavBackup"].(map[string]any)
	cfg := parseWebdavConfig(wdMap)
	applyRemoteRunOptions(&cfg.BackupScope, &cfg.IncludeAgentState, &cfg.IncludeSQLiteBackup, opts)
	if err := assertSafeWebdavConfig(&cfg, s.getOutboundPolicy().AllowPrivate); err != nil {
		return nil, err
	}
	return s.runRemoteBackup(ctx, webdavBackend{s: s, cfg: cfg}, trigger)
}

// RunWebdavSQLiteBackup creates a gzipped SQLite VACUUM INTO snapshot and uploads it directly to WebDAV.
func (s *Service) RunWebdavSQLiteBackup(ctx context.Context, _ string) (map[string]any, error) {
	cfg, err := s.loadWebdavConfig(ctx)
	if err != nil {
		return nil, err
	}
	return s.runRemoteSQLiteBackup(ctx, webdavBackend{s: s, cfg: cfg})
}

// DownloadWebdavBackup fetches and parses a JSON backup file from WebDAV.
func (s *Service) DownloadWebdavBackup(ctx context.Context, filePath string) (any, error) {
	cfg, err := s.loadWebdavConfig(ctx)
	if err != nil {
		return nil, err
	}
	return s.downloadRemoteBackup(ctx, webdavBackend{s: s, cfg: cfg}, filePath)
}

// DownloadWebdavRaw fetches raw bytes for either a .json or .db.gz backup file from WebDAV.
func (s *Service) DownloadWebdavRaw(ctx context.Context, filePath string) ([]byte, string, string, error) {
	cfg, err := s.loadWebdavConfig(ctx)
	if err != nil {
		return nil, "", "", err
	}
	return s.downloadRemoteRaw(ctx, webdavBackend{s: s, cfg: cfg}, filePath)
}

// DeleteWebdavBackup deletes a backup file (.json or .db.gz) from WebDAV.
func (s *Service) DeleteWebdavBackup(ctx context.Context, filePath string) error {
	cfg, err := s.loadWebdavConfig(ctx)
	if err != nil {
		return err
	}
	return s.deleteRemoteBackup(ctx, webdavBackend{s: s, cfg: cfg}, filePath)
}
