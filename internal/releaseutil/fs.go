package releaseutil

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// AtomicInstallFile streams srcPath to a staging file next to destPath, sets perm, and atomically renames it into place.
func AtomicInstallFile(srcPath, destPath string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.CreateTemp(filepath.Dir(destPath), filepath.Base(destPath)+".new.*")
	if err != nil {
		return err
	}
	tmpDest := out.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpDest)
		}
	}()

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpDest, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpDest, destPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// AtomicWriteFile writes data to a sibling temp file with explicit fsync and perm, then atomically renames it to destPath.
func AtomicWriteFile(destPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := os.CreateTemp(dir, filepath.Base(destPath)+".tmp.*")
	if err != nil {
		return err
	}
	tmpDest := out.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpDest)
		}
	}()

	if err := out.Chmod(perm); err != nil {
		_ = out.Close()
		return err
	}
	if _, err := out.Write(data); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpDest, destPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ReplaceExecutableFile atomically replaces exePath with tmpPath, handling Windows running-binary .old rotation and rollback.
func ReplaceExecutableFile(tmpPath, exePath, goos string) error {
	if goos == "windows" {
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			_ = os.Remove(tmpPath)
			return fmt.Errorf("rotate running executable failed: %w", err)
		}
		if err := os.Rename(tmpPath, exePath); err != nil {
			_ = os.Remove(tmpPath)
			if rbErr := os.Rename(oldPath, exePath); rbErr != nil {
				return fmt.Errorf("replace worker executable failed: %w (rollback also failed: %v)", err, rbErr)
			}
			return fmt.Errorf("replace worker executable failed (rolled back): %w", err)
		}
		return nil
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace worker executable failed: %w", err)
	}
	return nil
}

// ReplaceExecutableWithBackup preserves the existing exePath at exePath+".bak" before atomically
// swapping tmpPath into place. If exePath does not exist yet, backupPath is empty.
func ReplaceExecutableWithBackup(tmpPath, exePath, goos string) (string, error) {
	backupPath := ""
	if info, err := os.Stat(exePath); err == nil && !info.IsDir() {
		candidate := exePath + ".bak"
		if err := AtomicInstallFile(exePath, candidate, 0o755); err != nil {
			_ = os.Remove(tmpPath)
			return "", fmt.Errorf("backup existing executable to %s failed: %w", candidate, err)
		}
		backupPath = candidate
	}
	if err := ReplaceExecutableFile(tmpPath, exePath, goos); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

// RestoreExecutableBackup restores a previously captured .bak binary back into exePath
// and removes backupPath once the restore swap succeeds.
func RestoreExecutableBackup(backupPath, exePath, goos string) error {
	if backupPath == "" {
		return fmt.Errorf("missing executable backup path")
	}
	info, err := os.Stat(backupPath)
	if err != nil || info.IsDir() {
		return fmt.Errorf("executable backup %s unavailable: %w", backupPath, err)
	}

	dir := filepath.Dir(exePath)
	tmpRestore, err := os.CreateTemp(dir, filepath.Base(exePath)+".restore.*")
	if err != nil {
		return fmt.Errorf("create restore staging file failed: %w", err)
	}
	tmpPath := tmpRestore.Name()
	_ = tmpRestore.Close()

	if err := AtomicInstallFile(backupPath, tmpPath, 0o755); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("stage backup restore failed: %w", err)
	}
	if err := ReplaceExecutableFile(tmpPath, exePath, goos); err != nil {
		return err
	}
	_ = os.Remove(backupPath)
	return nil
}
