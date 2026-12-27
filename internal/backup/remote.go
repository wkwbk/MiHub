package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/httpx"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/repo"
)

const (
	maxRemoteSQLiteUploadBytes = 100 * 1024 * 1024
	maxRemoteDownloadBytes     = 100 * 1024 * 1024
	maxRemoteJSONDownloadBytes = 20 * 1024 * 1024
)

type commonRemoteBackupConfig struct {
	Enabled             bool
	Endpoint            string
	FilenameTemplate    string
	BackupScope         string
	IncludeAgentState   bool
	IncludeSQLiteBackup bool
	AutoBackup          bool
	Interval            string
	RetentionCount      int
	EncryptionPassword  string
}

func parseCommonRemoteBackupConfig(raw map[string]any) commonRemoteBackupConfig {
	cfg := commonRemoteBackupConfig{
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
	if s, ok := raw["encryptionPassword"].(string); ok {
		cfg.EncryptionPassword = s
	}
	return cfg
}

type remoteFileRef struct {
	Path string
	Kind string
}

type remoteMeta struct {
	logLabel            string
	displayLabel        string
	targetPrefix        string
	settingsKey         string
	cacheKey            string
	backupScope         string
	filenameTemplate    string
	includeAgentState   bool
	includeSQLiteBackup bool
	retentionCount      int
	encryptionPassword  string
}

type remoteBackend interface {
	meta() remoteMeta
	prepare(ctx context.Context) error
	buildPath(filename string) string
	validatePath(rawPath string, allowSQLite bool) (safePath, kind string, err error)
	listRefs(ctx context.Context) ([]remoteFileRef, error)
	put(ctx context.Context, remotePath string, body []byte, contentType, opLabel string) error
	putFile(ctx context.Context, remotePath, localPath, contentType, opLabel string) error
	get(ctx context.Context, remotePath string, maxBytes int64) ([]byte, error)
	delete(ctx context.Context, remotePath string) error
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

func validatePathSegments(rawPath string) error {
	if hasTraversalSegments(rawPath) {
		return fmt.Errorf("traversal")
	}
	if decoded, err := url.PathUnescape(rawPath); err == nil && hasTraversalSegments(decoded) {
		return fmt.Errorf("traversal")
	}
	return nil
}

func backupStaticNamePrefix(tpl string) string {
	trimmed := strings.TrimSpace(tpl)
	if idx := strings.Index(trimmed, "{"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if trimmed == "" {
		return "mihub-backup-"
	}
	return trimmed
}

func backupObjectKind(key string) string {
	lower := strings.ToLower(strings.TrimSpace(key))
	if strings.HasSuffix(lower, ".db.gz") || strings.HasSuffix(lower, ".db.gz.enc") {
		return "sqlite"
	}
	if strings.HasSuffix(lower, ".json") {
		return "json"
	}
	return ""
}

func isManagedBackupFilename(base, namePrefix string) bool {
	return strings.Contains(base, "mihub-backup-") || strings.HasPrefix(base, namePrefix)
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

func formatSQLiteBackupFilename(tpl string) string {
	name := formatBackupFilename(tpl)
	if len(name) >= len(".json") && strings.EqualFold(name[len(name)-len(".json"):], ".json") {
		return name[:len(name)-len(".json")] + ".db.gz"
	}
	return name + ".db.gz"
}

func mergeRemoteConfigMap(saved, override map[string]any, settingsKey, secretKey string) map[string]any {
	merged := make(map[string]any)
	for k, v := range saved {
		merged[k] = v
	}
	if incoming, ok := override[settingsKey].(map[string]any); ok && incoming != nil {
		for k, v := range incoming {
			merged[k] = v
		}
	} else {
		for k, v := range override {
			merged[k] = v
		}
	}
	if sec, _ := merged[secretKey].(string); strings.TrimSpace(sec) == "" && saved != nil {
		merged[secretKey] = saved[secretKey]
	}
	return merged
}

func applyRemoteRunOptions(scope *string, incAgent, incSQLite *bool, opts RemoteRunOptions) {
	if opts.Scope == "dataOnly" || opts.Scope == "dataAndSettings" {
		*scope = opts.Scope
	}
	if opts.IncludeAgentState != nil {
		*incAgent = *opts.IncludeAgentState
	}
	if opts.IncludeSQLiteBackup != nil {
		*incSQLite = *opts.IncludeSQLiteBackup
	}
}

func (s *Service) updateRemoteBackupStatus(ctx context.Context, settingsKey, cacheKey, status, msg, remoteFile string) (string, int64) {
	now := httpx.NowISO()
	cfgVer, _ := s.settings.UpdateMapAtomicWithVersion(ctx, repo.SettingsKeyMain, func(freshMain map[string]any) (bool, error) {
		cur, _ := freshMain[settingsKey].(map[string]any)
		if cur == nil {
			cur = map[string]any{}
		} else {
			cloned := make(map[string]any, len(cur)+5)
			for k, v := range cur {
				cloned[k] = v
			}
			cur = cloned
		}
		cur["lastBackupAt"] = now
		cur["lastCheckedAt"] = now
		cur["lastBackupStatus"] = status
		cur["lastBackupMessage"] = msg
		cur["lastBackupFile"] = remoteFile
		freshMain[settingsKey] = cur
		return true, nil
	})
	if s.cache != nil && cacheKey != "" {
		_ = s.cache.PutJSON(ctx, cacheKey, now, nil)
	}
	return now, cfgVer
}

func (s *Service) pruneRemoteBackupsByKind(ctx context.Context, b remoteBackend, kind string) {
	retention := b.meta().retentionCount
	if retention <= 0 {
		return
	}
	existing, listErr := b.listRefs(ctx)
	if listErr != nil {
		return
	}
	filtered := make([]remoteFileRef, 0, len(existing))
	for _, entry := range existing {
		if entry.Kind == kind {
			filtered = append(filtered, entry)
		}
	}
	if len(filtered) <= retention {
		return
	}
	for _, stale := range filtered[retention:] {
		_ = b.delete(ctx, stale.Path)
	}
}

func (s *Service) uploadRemoteSQLiteSnapshot(ctx context.Context, b remoteBackend) (string, int, error) {
	meta := b.meta()
	tmpDir, err := os.MkdirTemp("", "mihub-hotbackup-gz-*")
	if err != nil {
		return "", 0, err
	}
	defer os.RemoveAll(tmpDir)

	gzPath := filepath.Join(tmpDir, "snapshot.db.gz")
	gzFile, err := os.OpenFile(gzPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", 0, err
	}
	if err := s.HotBackupGzip(ctx, gzFile); err != nil {
		_ = gzFile.Close()
		return "", 0, err
	}
	info, err := gzFile.Stat()
	if closeErr := gzFile.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", 0, err
	}
	size := info.Size()
	if size > maxRemoteSQLiteUploadBytes {
		return "", 0, fmt.Errorf("SQLite 热备份压缩体积超过 %d MB 上限", maxRemoteSQLiteUploadBytes/(1024*1024))
	}
	uploadPath := gzPath
	uploadSize := size
	contentType := "application/gzip"
	remoteFilename := formatSQLiteBackupFilename(meta.filenameTemplate)
	if strings.TrimSpace(meta.encryptionPassword) != "" {
		gzBytes, readErr := os.ReadFile(gzPath)
		if readErr != nil {
			return "", 0, readErr
		}
		encBytes, encErr := EncryptBytesWithPassword(gzBytes, meta.encryptionPassword)
		if encErr != nil {
			return "", 0, encErr
		}
		encPath := filepath.Join(tmpDir, "snapshot.db.gz.enc")
		if writeErr := os.WriteFile(encPath, encBytes, 0o600); writeErr != nil {
			return "", 0, writeErr
		}
		uploadPath = encPath
		uploadSize = int64(len(encBytes))
		contentType = "application/octet-stream"
		remoteFilename += ".enc"
	}
	remotePath := b.buildPath(remoteFilename)
	if err := b.putFile(ctx, remotePath, uploadPath, contentType, "上传 "+meta.displayLabel+" SQLite 热备份"); err != nil {
		return remotePath, 0, err
	}
	s.pruneRemoteBackupsByKind(ctx, b, "sqlite")
	return remotePath, int(uploadSize), nil
}

func (s *Service) runRemoteBackup(ctx context.Context, b remoteBackend, trigger string) (map[string]any, error) {
	meta := b.meta()
	if trigger == "" {
		trigger = "manual"
	}
	if err := b.prepare(ctx); err != nil {
		logging.L(ctx, "backup").ErrorContext(ctx, "remote backup prepare failed", "op", "backup.remote_prepare", "provider", meta.logLabel, "err", err.Error())
		s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", err.Error(), "")
		return nil, err
	}
	incAgent := meta.includeAgentState
	payload, err := s.Export(ctx, ExportOptions{
		Scope:             meta.backupScope,
		Trigger:           trigger,
		IncludeAgentState: &incAgent,
	})
	if err != nil {
		logging.L(ctx, "backup").ErrorContext(ctx, "remote backup export failed", "op", "backup.remote_export", "provider", meta.logLabel, "err", err.Error())
		s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", err.Error(), "")
		return nil, err
	}
	var bodyBytes []byte
	if strings.TrimSpace(meta.encryptionPassword) != "" {
		env, encErr := EncryptPayload(payload, meta.encryptionPassword)
		if encErr != nil {
			s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", encErr.Error(), "")
			return nil, encErr
		}
		bodyBytes, err = json.MarshalIndent(env, "", "  ")
	} else {
		bodyBytes, err = json.MarshalIndent(payload, "", "  ")
	}
	if err != nil {
		s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", err.Error(), "")
		return nil, err
	}

	remotePath := b.buildPath(formatBackupFilename(meta.filenameTemplate))
	if err := b.put(ctx, remotePath, bodyBytes, "application/json; charset=utf-8", "上传 "+meta.displayLabel+" 备份"); err != nil {
		logging.L(ctx, "backup").ErrorContext(ctx, "remote backup upload failed", "op", "backup.remote_upload", "provider", meta.logLabel, "remote_path", remotePath, "err", err.Error())
		s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", err.Error(), remotePath)
		return nil, err
	}

	var sqlitePath string
	var sqliteSize int
	if meta.includeSQLiteBackup {
		sqlitePath, sqliteSize, err = s.uploadRemoteSQLiteSnapshot(ctx, b)
		if err != nil {
			logging.L(ctx, "backup").ErrorContext(ctx, "remote sqlite upload failed", "op", "backup.remote_sqlite_upload", "provider", meta.logLabel, "remote_path", sqlitePath, "err", err.Error())
			s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", err.Error(), remotePath)
			return nil, err
		}
	}

	s.pruneRemoteBackupsByKind(ctx, b, "json")

	msg := fmt.Sprintf("备份已上传到 %s%s", meta.targetPrefix, remotePath)
	if sqlitePath != "" {
		msg = fmt.Sprintf("备份已上传到 %s%s（含 SQLite 热备份 %s）", meta.targetPrefix, remotePath, path.Base(sqlitePath))
	}
	_, cfgVer := s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "success", msg, remotePath)

	out := map[string]any{
		"success":   true,
		"message":   msg,
		"file":      remotePath,
		"size":      len(bodyBytes),
		"scope":     meta.backupScope,
		"timestamp": payload.ExportedAt,
	}
	if cfgVer > 0 {
		out["configVersion"] = cfgVer
	}
	if payload.AgentBackupStatus != "" {
		out["agentBackupStatus"] = payload.AgentBackupStatus
	}
	if sqlitePath != "" {
		out["sqliteFile"] = sqlitePath
		out["sqliteSize"] = sqliteSize
	}
	return out, nil
}

func (s *Service) runRemoteSQLiteBackup(ctx context.Context, b remoteBackend) (map[string]any, error) {
	meta := b.meta()
	if err := b.prepare(ctx); err != nil {
		logging.L(ctx, "backup").ErrorContext(ctx, "remote sqlite prepare failed", "op", "backup.remote_sqlite_prepare", "provider", meta.logLabel, "err", err.Error())
		s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", err.Error(), "")
		return nil, err
	}
	remotePath, size, err := s.uploadRemoteSQLiteSnapshot(ctx, b)
	if err != nil {
		logging.L(ctx, "backup").ErrorContext(ctx, "remote sqlite backup failed", "op", "backup.remote_sqlite", "provider", meta.logLabel, "remote_path", remotePath, "err", err.Error())
		s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "failed", err.Error(), remotePath)
		return nil, err
	}
	msg := fmt.Sprintf("SQLite 热备份已上传到 %s%s", meta.targetPrefix, remotePath)
	now, cfgVer := s.updateRemoteBackupStatus(ctx, meta.settingsKey, meta.cacheKey, "success", msg, remotePath)
	out := map[string]any{
		"success":   true,
		"message":   msg,
		"file":      remotePath,
		"size":      size,
		"kind":      "sqlite",
		"timestamp": now,
	}
	if cfgVer > 0 {
		out["configVersion"] = cfgVer
	}
	return out, nil
}

func (s *Service) downloadRemoteBackup(ctx context.Context, b remoteBackend, filePath string) (any, error) {
	meta := b.meta()
	safePath, _, err := b.validatePath(filePath, false)
	if err != nil {
		return nil, err
	}
	rawBytes, err := b.get(ctx, safePath, maxRemoteJSONDownloadBytes+1)
	if err != nil {
		return nil, err
	}
	if len(rawBytes) > maxRemoteJSONDownloadBytes {
		return nil, fmt.Errorf("%s 备份文件超过 %d MB 恢复上限", meta.displayLabel, maxRemoteJSONDownloadBytes/(1024*1024))
	}
	var out any
	if err := json.Unmarshal(rawBytes, &out); err != nil {
		return nil, fmt.Errorf("无效的备份文件格式: %w", err)
	}
	return out, nil
}

func (s *Service) downloadRemoteRaw(ctx context.Context, b remoteBackend, filePath string) ([]byte, string, string, error) {
	meta := b.meta()
	safePath, kind, err := b.validatePath(filePath, true)
	if err != nil {
		return nil, "", "", err
	}
	rawBytes, err := b.get(ctx, safePath, maxRemoteDownloadBytes+1)
	if err != nil {
		return nil, "", "", err
	}
	if len(rawBytes) > maxRemoteDownloadBytes {
		return nil, "", "", fmt.Errorf("%s 备份文件超过 %d MB 下载上限", meta.displayLabel, maxRemoteDownloadBytes/(1024*1024))
	}
	contentType := "application/json; charset=utf-8"
	if kind == "sqlite" {
		if strings.HasSuffix(strings.ToLower(safePath), ".db.gz.enc") {
			contentType = "application/octet-stream"
		} else {
			contentType = "application/gzip"
		}
	}
	return rawBytes, path.Base(safePath), contentType, nil
}

func (s *Service) deleteRemoteBackup(ctx context.Context, b remoteBackend, filePath string) error {
	safePath, _, err := b.validatePath(filePath, true)
	if err != nil {
		return err
	}
	return b.delete(ctx, safePath)
}

// RunWebdavBackupDefault triggers a WebDAV backup using the default configured scope.
func (s *Service) RunWebdavBackupDefault(ctx context.Context, trigger string) (map[string]any, error) {
	return s.RunWebdavBackup(ctx, trigger, "")
}

// RunR2BackupDefault triggers a Cloudflare R2 backup using the default configured scope.
func (s *Service) RunR2BackupDefault(ctx context.Context, trigger string) (map[string]any, error) {
	return s.RunR2Backup(ctx, trigger, "")
}
