package logging

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxFileSizeMB = 20
	defaultMaxBackups    = 5
	defaultMaxAgeDays    = 14
)

// RotatingFileWriter writes log lines to an active file and rotates/compresses older files.
type RotatingFileWriter struct {
	mu         sync.Mutex
	compressMu sync.Mutex
	compressWG sync.WaitGroup
	dir        string
	filename   string
	stem       string
	ext        string
	maxBytes   int64
	maxBackups int
	maxAge     time.Duration
	file       *os.File
	size       int64
	closed     bool
}

// NewRotatingFileWriter creates or opens a log file in dir with size/age/count rotation.
func NewRotatingFileWriter(dir, filename string, maxSizeMB, maxBackups, maxAgeDays int) (*RotatingFileWriter, error) {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		return nil, fmt.Errorf("log directory cannot be empty")
	}
	absDir, err := filepath.Abs(cleanDir)
	if err != nil {
		return nil, fmt.Errorf("resolve log dir: %w", err)
	}
	baseName := filepath.Base(strings.TrimSpace(filename))
	if baseName == "" || baseName == "." || baseName == string(filepath.Separator) {
		baseName = "master.log"
	}
	if maxSizeMB <= 0 {
		maxSizeMB = defaultMaxFileSizeMB
	}
	if maxBackups <= 0 {
		maxBackups = defaultMaxBackups
	}
	if maxAgeDays <= 0 {
		maxAgeDays = defaultMaxAgeDays
	}

	if err := os.MkdirAll(absDir, 0o700); err != nil {
		return nil, fmt.Errorf("create log directory %s: %w", absDir, err)
	}

	ext := filepath.Ext(baseName)
	stem := strings.TrimSuffix(baseName, ext)
	if stem == "" {
		stem = baseName
		ext = ".log"
	}

	w := &RotatingFileWriter{
		dir:        absDir,
		filename:   baseName,
		stem:       stem,
		ext:        ext,
		maxBytes:   int64(maxSizeMB) * 1024 * 1024,
		maxBackups: maxBackups,
		maxAge:     time.Duration(maxAgeDays) * 24 * time.Hour,
	}
	if err := w.openActiveLocked(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *RotatingFileWriter) activePath() string {
	return filepath.Join(w.dir, w.filename)
}

func (w *RotatingFileWriter) openActiveLocked() error {
	f, err := os.OpenFile(w.activePath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open log file %s: %w", w.activePath(), err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat log file %s: %w", w.activePath(), err)
	}
	w.file = f
	w.size = info.Size()
	return nil
}

// Write implements io.Writer and rotates the active log file before exceeding maxBytes.
func (w *RotatingFileWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return 0, os.ErrClosed
	}
	if w.file == nil {
		if err := w.openActiveLocked(); err != nil {
			return 0, err
		}
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *RotatingFileWriter) rotateLocked() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}

	active := w.activePath()
	stamp := time.Now().Format("20060102-150405.000")
	stamp = strings.ReplaceAll(stamp, ".", "-")
	rotatedName := fmt.Sprintf("%s-%s%s", w.stem, stamp, w.ext)
	rotatedPath := filepath.Join(w.dir, rotatedName)
	for i := 1; ; i++ {
		if _, err := os.Stat(rotatedPath); os.IsNotExist(err) {
			break
		}
		rotatedName = fmt.Sprintf("%s-%s-%d%s", w.stem, stamp, i, w.ext)
		rotatedPath = filepath.Join(w.dir, rotatedName)
	}

	if err := os.Rename(active, rotatedPath); err != nil && !os.IsNotExist(err) {
		// Reopen active file so logging can continue even if rename failed.
		_ = w.openActiveLocked()
		return fmt.Errorf("rotate log file: %w", err)
	}

	if _, err := os.Stat(rotatedPath); err == nil {
		w.compressWG.Add(1)
		go func(path string) {
			defer w.compressWG.Done()
			w.compressMu.Lock()
			defer w.compressMu.Unlock()
			_ = compressFileGzip(path)
			w.pruneBackups()
		}(rotatedPath)
	}
	return w.openActiveLocked()
}

func compressFileGzip(srcPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	dstPath := srcPath + ".gz"
	tmpFile, err := os.CreateTemp(filepath.Dir(dstPath), filepath.Base(dstPath)+".tmp.*")
	if err != nil {
		_ = src.Close()
		return err
	}
	tmpPath := tmpFile.Name()
	if chmodErr := tmpFile.Chmod(0o600); chmodErr != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		_ = src.Close()
		return chmodErr
	}
	gz := gzip.NewWriter(tmpFile)
	_, copyErr := io.Copy(gz, src)
	closeGzErr := gz.Close()
	syncErr := tmpFile.Sync()
	closeDstErr := tmpFile.Close()
	closeSrcErr := src.Close()
	if copyErr != nil || closeGzErr != nil || syncErr != nil || closeDstErr != nil || closeSrcErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return copyErr
		}
		if closeGzErr != nil {
			return closeGzErr
		}
		if syncErr != nil {
			return syncErr
		}
		if closeDstErr != nil {
			return closeDstErr
		}
		return closeSrcErr
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Remove(srcPath)
	return nil
}

func (w *RotatingFileWriter) isBackupFilename(name string) bool {
	if name == w.filename {
		return false
	}
	prefix := w.stem + "-"
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	return strings.HasSuffix(name, w.ext) || strings.HasSuffix(name, w.ext+".gz")
}

func (w *RotatingFileWriter) pruneBackups() {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	type backupItem struct {
		path    string
		modTime time.Time
	}
	var backups []backupItem
	cutoff := time.Now().Add(-w.maxAge)
	for _, ent := range entries {
		if ent.IsDir() || !w.isBackupFilename(ent.Name()) {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			continue
		}
		fullPath := filepath.Join(w.dir, ent.Name())
		if w.maxAge > 0 && info.ModTime().Before(cutoff) {
			_ = os.Remove(fullPath)
			continue
		}
		backups = append(backups, backupItem{
			path:    fullPath,
			modTime: info.ModTime(),
		})
	}
	if w.maxBackups > 0 && len(backups) > w.maxBackups {
		sort.Slice(backups, func(i, j int) bool {
			return backups[i].modTime.After(backups[j].modTime)
		})
		for _, old := range backups[w.maxBackups:] {
			_ = os.Remove(old.path)
		}
	}
}

// ActivePath returns the full path to the active log file.
func (w *RotatingFileWriter) ActivePath() string {
	return w.activePath()
}

// ListFiles returns the active log file and rotated backups sorted newest-first.
func (w *RotatingFileWriter) ListFiles() []LogFileInfo {
	w.mu.Lock()
	defer w.mu.Unlock()

	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return nil
	}
	var files []LogFileInfo
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		isCurrent := name == w.filename
		if !isCurrent && !w.isBackupFilename(name) {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			continue
		}
		files = append(files, LogFileInfo{
			Name:    name,
			Size:    info.Size(),
			ModTime: info.ModTime().UTC().Format(time.RFC3339),
			Current: isCurrent,
		})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Current != files[j].Current {
			return files[i].Current
		}
		return files[i].ModTime > files[j].ModTime
	})
	return files
}

// ResolveFilePath validates name against tracked log files and returns its absolute path.
func (w *RotatingFileWriter) ResolveFilePath(name string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		trimmed = w.filename
	}
	if trimmed != filepath.Base(trimmed) || strings.Contains(trimmed, "..") {
		return "", false
	}
	for _, item := range w.ListFiles() {
		if item.Name == trimmed {
			return filepath.Join(w.dir, item.Name), true
		}
	}
	return "", false
}

// Close closes the underlying file handle and waits for pending background rotation compressions.
func (w *RotatingFileWriter) Close() error {
	w.mu.Lock()
	w.closed = true
	var err error
	if w.file != nil {
		err = w.file.Close()
		w.file = nil
	}
	w.mu.Unlock()
	w.compressWG.Wait()
	return err
}
