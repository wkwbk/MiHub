package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateAndReplaceWorkerBinarySmokeCheckAndBackup(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "mihub-worker")
	oldBytes := []byte("old-worker-binary")
	badBytes := []byte("broken-worker-binary")
	goodBytes := []byte("new-worker-binary")

	if err := os.WriteFile(exePath, oldBytes, 0o755); err != nil {
		t.Fatalf("write original exe: %v", err)
	}

	origSmoke := workerBinarySmokeCheck
	t.Cleanup(func() { workerBinarySmokeCheck = origSmoke })

	// 1. Failing smoke check must abort replacement and preserve existing executable.
	badTmp := filepath.Join(dir, "mihub-worker.new.bad")
	if err := os.WriteFile(badTmp, badBytes, 0o755); err != nil {
		t.Fatalf("write bad staged exe: %v", err)
	}
	workerBinarySmokeCheck = func(ctx context.Context, binPath string) error {
		return errors.New("exit status 2")
	}
	if _, err := validateAndReplaceWorkerBinary(context.Background(), badTmp, exePath, "linux"); err == nil {
		t.Fatal("expected smoke check failure to abort replacement")
	}
	gotAfterFail, err := os.ReadFile(exePath)
	if err != nil || !bytes.Equal(gotAfterFail, oldBytes) {
		t.Fatalf("original executable modified after failed smoke check: %q err=%v", gotAfterFail, err)
	}
	if _, err := os.Stat(badTmp); !os.IsNotExist(err) {
		t.Fatalf("expected failed staged binary removed, err=%v", err)
	}

	// 2. Passing smoke check swaps binary and writes previous version to .bak.
	goodTmp := filepath.Join(dir, "mihub-worker.new.good")
	if err := os.WriteFile(goodTmp, goodBytes, 0o755); err != nil {
		t.Fatalf("write good staged exe: %v", err)
	}
	workerBinarySmokeCheck = func(ctx context.Context, binPath string) error {
		return nil
	}
	bakPath, err := validateAndReplaceWorkerBinary(context.Background(), goodTmp, exePath, "linux")
	if err != nil {
		t.Fatalf("validateAndReplaceWorkerBinary failed: %v", err)
	}
	if bakPath != exePath+".bak" {
		t.Fatalf("bakPath = %q, want %q", bakPath, exePath+".bak")
	}
	gotExe, err := os.ReadFile(exePath)
	if err != nil || !bytes.Equal(gotExe, goodBytes) {
		t.Fatalf("new executable mismatch: %q err=%v", gotExe, err)
	}
	gotBak, err := os.ReadFile(bakPath)
	if err != nil || !bytes.Equal(gotBak, oldBytes) {
		t.Fatalf("backup mismatch: %q err=%v", gotBak, err)
	}
}
