package releaseutil

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAtomicWriteFileCreatesOverwritesAndLeavesNoTemps(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "config.json")

	first := []byte(`{"version":1}`)
	if err := AtomicWriteFile(target, first, 0o640); err != nil {
		t.Fatalf("first AtomicWriteFile: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile first: %v", err)
	}
	if !bytes.Equal(got, first) {
		t.Fatalf("first content mismatch: got %q, want %q", got, first)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat first: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Fatalf("first mode=%#o, want 0640", info.Mode().Perm())
	}

	second := []byte(`{"version":2,"extra":true}`)
	if err := AtomicWriteFile(target, second, 0o600); err != nil {
		t.Fatalf("second AtomicWriteFile: %v", err)
	}
	got, err = os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile second: %v", err)
	}
	if !bytes.Equal(got, second) {
		t.Fatalf("second content mismatch: got %q, want %q", got, second)
	}
	info, err = os.Stat(target)
	if err != nil {
		t.Fatalf("Stat second: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("second mode=%#o, want 0600", info.Mode().Perm())
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Fatalf("expected only config.json with zero leftover temp files, got %v", entries)
	}

	nested := filepath.Join(dir, "nested", "dir", "sub.txt")
	if err := AtomicWriteFile(nested, []byte("nested"), 0o640); err != nil {
		t.Fatalf("AtomicWriteFile nested dir: %v", err)
	}
	got, err = os.ReadFile(nested)
	if err != nil || string(got) != "nested" {
		t.Fatalf("ReadFile nested: got=%q err=%v", got, err)
	}

	blocked := filepath.Join(target, "child.txt")
	if err := AtomicWriteFile(blocked, []byte("x"), 0o600); err == nil {
		t.Fatalf("expected error writing when parent path is a regular file")
	}
}

func TestReplaceExecutableWithBackupAndRestore(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "mihub-worker")
	oldBytes := []byte("worker-v1.0.0-binary")
	newBytes := []byte("worker-v1.1.0-binary")
	tmpPath := filepath.Join(dir, "mihub-worker.new.123")

	if err := os.WriteFile(exePath, oldBytes, 0o755); err != nil {
		t.Fatalf("write original exe: %v", err)
	}
	if err := os.WriteFile(tmpPath, newBytes, 0o755); err != nil {
		t.Fatalf("write staged exe: %v", err)
	}

	backupPath, err := ReplaceExecutableWithBackup(tmpPath, exePath, "linux")
	if err != nil {
		t.Fatalf("ReplaceExecutableWithBackup: %v", err)
	}
	wantBackup := exePath + ".bak"
	if backupPath != wantBackup {
		t.Fatalf("backupPath = %q, want %q", backupPath, wantBackup)
	}

	gotExe, err := os.ReadFile(exePath)
	if err != nil || !bytes.Equal(gotExe, newBytes) {
		t.Fatalf("replaced exe mismatch: got=%q err=%v", gotExe, err)
	}
	gotBak, err := os.ReadFile(backupPath)
	if err != nil || !bytes.Equal(gotBak, oldBytes) {
		t.Fatalf("backup bytes mismatch: got=%q err=%v", gotBak, err)
	}

	if err := RestoreExecutableBackup(backupPath, exePath, "linux"); err != nil {
		t.Fatalf("RestoreExecutableBackup: %v", err)
	}
	restoredExe, err := os.ReadFile(exePath)
	if err != nil || !bytes.Equal(restoredExe, oldBytes) {
		t.Fatalf("restored exe mismatch: got=%q err=%v", restoredExe, err)
	}
	if _, err := os.Stat(backupPath); !os.IsNotExist(err) {
		t.Fatalf("expected backup %s removed after restore, err=%v", backupPath, err)
	}
}
