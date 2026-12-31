package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

// SingboxSupervisor manages on-demand lifecycle of the sing-box process (started only when Hysteria2/TUIC inbounds exist).
type SingboxSupervisor struct {
	processRuntime
	certsDir string
}

func newSingboxSupervisor(bin, configPath, certsDir, masterBase, workerToken string, dryRun bool, logs *sysmon.RingLog) *SingboxSupervisor {
	return &SingboxSupervisor{
		processRuntime: processRuntime{
			bin:          bin,
			configPath:   configPath,
			masterBase:   masterBase,
			workerToken:  workerToken,
			dryRun:       dryRun,
			logs:         logs,
			coreName:     "sing-box",
			processLabel: "sing-box",
			writeLabel:   "sing-box",
			validateArgs: func(cfgPath string) []string {
				return []string{"check", "-c", cfgPath}
			},
			emptyBinMsg: "sing-box binary path is empty; config saved only",
			stopLogMsg:  "[worker] stopped sing-box",
		},
		certsDir: certsDir,
	}
}

func (s *SingboxSupervisor) prepareConfigLocked(configJSON string, selfSignedDomains []string) (*stagedConfig, error) {
	trimmed := strings.TrimSpace(configJSON)
	if trimmed == "" {
		return &stagedConfig{stopOnly: true}, nil
	}
	resolved, err := selfsigned.ProvisionAndBind(configJSON, s.certsDir, selfSignedDomains)
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		appendLogLine(s.logs, "[worker] sing-box self-signed cert setup failed: "+err.Error())
		return nil, err
	}
	isRunning, _ := s.Status()
	if isRunning && !s.dryRun {
		if oldBytes, readErr := os.ReadFile(s.configPath); readErr == nil && bytes.Equal(oldBytes, []byte(resolved)) {
			s.mu.Lock()
			s.lastError = ""
			s.mu.Unlock()
			return &stagedConfig{configContent: resolved, unchanged: true}, nil
		}
	}
	tmp, err := s.stageAndValidateConfig(resolved)
	if err != nil {
		return nil, err
	}
	return &stagedConfig{tmpPath: tmp, configContent: resolved}, nil
}

func (s *SingboxSupervisor) commitPreparedConfigLocked(sc *stagedConfig) error {
	if sc == nil || sc.unchanged {
		s.mu.Lock()
		s.lastError = ""
		s.mu.Unlock()
		return nil
	}
	defer sc.Cleanup()
	if sc.stopOnly {
		s.mu.Lock()
		s.stopLocked()
		s.lastError = ""
		s.mu.Unlock()
		_ = os.Remove(s.configPath)
		_ = os.Remove(s.lastGoodPath())
		return nil
	}
	tmp := sc.tmpPath
	sc.tmpPath = ""
	return s.commitStagedConfig(tmp, sc.configContent)
}

// PrepareConfigWithSelfSigned provisions declared self-signed certs and validates sing-box config once without mutating the running process.
func (s *SingboxSupervisor) PrepareConfigWithSelfSigned(configJSON string, selfSignedDomains []string) (*stagedConfig, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	return s.prepareConfigLocked(configJSON, selfSignedDomains)
}

// PrepareConfig validates sing-box config once without mutating the running process.
func (s *SingboxSupervisor) PrepareConfig(configJSON string) (*stagedConfig, error) {
	return s.PrepareConfigWithSelfSigned(configJSON, nil)
}

// CommitPreparedConfig commits a previously prepared sing-box config without repeating validation.
func (s *SingboxSupervisor) CommitPreparedConfig(sc *stagedConfig) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	return s.commitPreparedConfigLocked(sc)
}

// ApplyConfigWithSelfSigned provisions declared self-signed certs and applies sing-box config.
func (s *SingboxSupervisor) ApplyConfigWithSelfSigned(configJSON string, selfSignedDomains []string) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	sc, err := s.prepareConfigLocked(configJSON, selfSignedDomains)
	if err != nil {
		return err
	}
	return s.commitPreparedConfigLocked(sc)
}

// ApplyConfig writes sing-box config, validates it, rolls back to last-known-good on startup crash,
// or stops sing-box cleanly if configJSON is empty.
func (s *SingboxSupervisor) ApplyConfig(configJSON string) error {
	return s.ApplyConfigWithSelfSigned(configJSON, nil)
}

// PreflightConfig resolves local self-signed certs and validates sing-box config without mutating the running process.
func (s *SingboxSupervisor) PreflightConfig(configJSON string) error {
	sc, err := s.PrepareConfig(configJSON)
	if err != nil {
		return err
	}
	sc.Cleanup()
	return nil
}

func (s *SingboxSupervisor) Restart() error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := os.Stat(s.configPath); err != nil {
		return nil // No active sing-box config; nothing to reload
	}
	return s.startLocked(true)
}

func (s *SingboxSupervisor) UpgradeSingbox(ctx context.Context, proxyPrefix string) (string, error) {
	suffix, isZip, err := releaseutil.SingboxAssetSuffix(runtime.GOOS, runtime.GOARCH, releaseutil.SingboxAssetOptions{})
	if err != nil {
		return "", fmt.Errorf("unsupported platform %s/%s for sing-box auto-upgrade", runtime.GOOS, runtime.GOARCH)
	}

	releaseURL := "https://api.github.com/repos/" + releaseutil.RepoSingBox + "/releases/latest"
	req, err := newDownloadRequest(ctx, releaseURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	rel, err := releaseutil.FetchGitHubRelease(ctx, workerDownloadHTTPClient, req)
	if err != nil {
		return "", fmt.Errorf("fetch sing-box release metadata failed: %w", err)
	}

	tagName := strings.TrimSpace(rel.TagName)
	assetName, downloadURL, expectedSHA, ok := releaseutil.SelectSingboxReleaseAsset(rel, suffix)
	if !ok {
		return "", fmt.Errorf("no matching sing-box release asset for %s (tag=%s)", suffix, tagName)
	}

	appendLogLine(s.logs, fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
	dlReq, err := newDownloadRequest(ctx, downloadURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	tmpArchPath, size, err := releaseutil.DownloadRequestToTemp(ctx, workerDownloadHTTPClient, dlReq, "mihub-singbox-*", releaseutil.DefaultMaxDownloadBytes)
	if err != nil {
		return "", fmt.Errorf("download sing-box archive failed: %w", err)
	}
	defer os.Remove(tmpArchPath)

	if expectedSHA == "" {
		return "", fmt.Errorf("missing SHA2-256 digest metadata for %s (%s)", assetName, tagName)
	}
	if err := releaseutil.VerifyFileSHA256(tmpArchPath, expectedSHA); err != nil {
		return "", fmt.Errorf("verify %s SHA2-256 failed: %w", assetName, err)
	}
	appendLogLine(s.logs, fmt.Sprintf("[worker] verified SHA2-256 for %s", assetName))

	wantBin := "sing-box"
	if runtime.GOOS == "windows" {
		wantBin = "sing-box.exe"
	}

	targetPath := s.currentBin()
	if resolved, err := exec.LookPath(targetPath); err == nil {
		targetPath = resolved
	} else if !filepath.IsAbs(targetPath) && !strings.ContainsRune(targetPath, filepath.Separator) {
		if runtime.GOOS == "linux" {
			targetPath = filepath.Join("/usr/local/bin", wantBin)
		} else {
			targetPath = filepath.Join(".", "data", "worker", "bin", wantBin)
		}
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return "", err
	}

	tmpF, err := os.CreateTemp(filepath.Dir(targetPath), filepath.Base(targetPath)+".new.*")
	if err != nil {
		return "", err
	}
	tmpBin := tmpF.Name()
	_ = tmpF.Close()
	if isZip {
		if err := releaseutil.ExtractFileFromZip(tmpArchPath, wantBin, tmpBin, 0o755, 0); err != nil {
			_ = os.Remove(tmpBin)
			return "", fmt.Errorf("extract zip (%d bytes): %w", size, err)
		}
	} else {
		if err := releaseutil.ExtractFileFromTarGz(tmpArchPath, wantBin, tmpBin, 0o755, 0); err != nil {
			_ = os.Remove(tmpBin)
			return "", err
		}
	}
	if f, oErr := os.Open(tmpBin); oErr == nil {
		_ = f.Sync()
		_ = f.Close()
	}

	s.applyMu.Lock()
	swapErr := s.swapBinaryAndRestart(tmpBin, targetPath, "replace sing-box binary failed", "upgraded sing-box but failed restart")
	s.applyMu.Unlock()
	if swapErr != nil {
		return "", swapErr
	}

	_, ver := s.RefreshVersion(ctx)
	if ver == "" {
		ver = tagName
	}
	appendLogLine(s.logs, fmt.Sprintf("[worker] upgraded sing-box to %s (%s)", ver, targetPath))
	return ver, nil
}
