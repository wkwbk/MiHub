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

func isWindowsDriveAbs(p string) bool {
	if len(p) < 3 {
		return false
	}
	drive := p[0]
	isAlpha := (drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z')
	return isAlpha && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

func cleanPurgePath(raw string) (string, bool) {
	if strings.HasPrefix(raw, "/") {
		if strings.Contains(raw, `\`) {
			return "", false
		}
		return path.Clean(raw), true
	}
	if isWindowsDriveAbs(raw) {
		rest := path.Clean(strings.ReplaceAll(raw[2:], `\`, "/"))
		return filepath.FromSlash(raw[:2] + rest), true
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw), true
	}
	return "", false
}

func isProtectedDir(cleaned string) bool {
	if _, ok := protectedSystemDirs[cleaned]; ok {
		return true
	}
	if isWindowsDriveAbs(cleaned) {
		rest := strings.ToLower(path.Clean(strings.ReplaceAll(cleaned[2:], `\`, "/")))
		switch rest {
		case "/", "/windows", "/users", "/program files", "/program files (x86)", "/programdata":
			return true
		}
	}
	if vol := filepath.VolumeName(cleaned); vol != "" {
		rest := strings.TrimPrefix(cleaned, vol)
		norm := strings.ToLower(strings.ReplaceAll(rest, `\`, "/"))
		if norm == "" || norm == "/" {
			return true
		}
		switch path.Clean(norm) {
		case "/", "/windows", "/users", "/program files", "/program files (x86)", "/programdata":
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

	canonical, ok := cleanPurgePath(trimmed)
	if !ok {
		return "", fmt.Errorf("拒绝删除非绝对或为空的%s: %s", label, trimmed)
	}

	if isProtectedDir(canonical) {
		return "", fmt.Errorf("拒绝删除受保护的系统目录 (%s): %s", label, canonical)
	}

	if resolved, err := filepath.EvalSymlinks(canonical); err == nil {
		if cleanResolved, ok := cleanPurgePath(resolved); ok && isProtectedDir(cleanResolved) {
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
