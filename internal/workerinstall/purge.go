package workerinstall

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var protectedSystemDirs = map[string]struct{}{
	"/":              {},
	"/bin":           {},
	"/boot":          {},
	"/dev":           {},
	"/etc":           {},
	"/home":          {},
	"/lib":           {},
	"/lib64":         {},
	"/opt":           {},
	"/proc":          {},
	"/root":          {},
	"/run":           {},
	"/sbin":          {},
	"/sys":           {},
	"/tmp":           {},
	"/usr":           {},
	"/usr/local":     {},
	"/usr/local/bin": {},
	"/var":           {},
	"/var/lib":       {},
}

func isProtectedDir(cleaned string) bool {
	if _, ok := protectedSystemDirs[cleaned]; ok {
		return true
	}
	if vol := filepath.VolumeName(cleaned); vol != "" {
		rest := strings.TrimPrefix(cleaned, vol)
		if rest == "" || rest == `\` || rest == "/" {
			return true
		}
	}
	return false
}

// ValidateSafePurgePath verifies that rawPath is an absolute non-system path safe for recursive deletion.
func ValidateSafePurgePath(rawPath, label string) (string, error) {
	if label == "" {
		label = "目标路径"
	}
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("拒绝删除非绝对或为空的%s: <empty>", label)
	}

	var canonical string
	if strings.HasPrefix(trimmed, "/") {
		canonical = path.Clean(trimmed)
	} else if filepath.IsAbs(trimmed) {
		canonical = filepath.Clean(trimmed)
	} else {
		return "", fmt.Errorf("拒绝删除非绝对或为空的%s: %s", label, trimmed)
	}

	if isProtectedDir(canonical) {
		return "", fmt.Errorf("拒绝删除受保护的系统目录 (%s): %s", label, canonical)
	}

	if resolved, err := filepath.EvalSymlinks(canonical); err == nil {
		cleanResolved := resolved
		if strings.HasPrefix(cleanResolved, "/") {
			cleanResolved = path.Clean(cleanResolved)
		} else {
			cleanResolved = filepath.Clean(cleanResolved)
		}
		if isProtectedDir(cleanResolved) {
			return "", fmt.Errorf("拒绝删除受保护的系统目录 (%s): %s -> %s", label, canonical, cleanResolved)
		}
	}
	return canonical, nil
}

// RemoveGlob deletes all files matching pattern, ignoring glob/remove errors.
func RemoveGlob(pattern string) {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return
	}
	for _, m := range matches {
		_ = os.Remove(m)
	}
}
