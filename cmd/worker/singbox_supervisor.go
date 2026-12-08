package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/singboxcfg"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

// SingboxSupervisor manages on-demand lifecycle of the sing-box process (started only when Hysteria2/TUIC inbounds exist).
type SingboxSupervisor struct {
	processRuntime
	bin          string
	configPath   string
	certsDir     string
	masterBase   string
	workerToken  string
	dryRun       bool
	logs         *sysmon.RingLog
	running      bool
	startupGrace time.Duration
	validateFn   func(binPath, cfgPath string) error
	commandFn    func(ctx context.Context, binPath string, args ...string) *exec.Cmd
}

func (s *SingboxSupervisor) procBinding() processBinding {
	return processBinding{
		bin:          &s.bin,
		configPath:   s.configPath,
		dryRun:       s.dryRun,
		logs:         s.logs,
		running:      &s.running,
		startupGrace: s.startupGrace,
		validateFn:   s.validateFn,
		commandFn:    s.commandFn,
		coreName:     "sing-box",
		processLabel: "sing-box",
		writeLabel:   "sing-box",
		validateArgs: func(cfgPath string) []string {
			return []string{"check", "-c", cfgPath}
		},
		emptyBinMsg: "sing-box binary path is empty; config saved only",
		stopLogMsg:  "[worker] stopped sing-box",
	}
}

func (s *SingboxSupervisor) lastGoodPath() string {
	return s.processRuntime.lastGoodPath(s.procBinding())
}

func (s *SingboxSupervisor) currentBin() string {
	return s.processRuntime.currentBin(s.procBinding())
}

func (s *SingboxSupervisor) Installed() (bool, string) {
	return s.processRuntime.installed(s.procBinding())
}

// ApplyConfig writes sing-box config (resolving local self-signed certs if needed), validates it,
// rolls back to last-known-good on startup crash, or stops sing-box cleanly if configJSON is empty.
func (s *SingboxSupervisor) ApplyConfig(configJSON string) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	b := s.procBinding()
	trimmed := strings.TrimSpace(configJSON)
	if trimmed == "" {
		s.mu.Lock()
		s.stopLocked(b)
		s.lastError = ""
		s.mu.Unlock()
		_ = os.Remove(s.configPath)
		_ = os.Remove(s.lastGoodPath())
		return nil
	}

	resolved, err := singboxcfg.ResolveSelfSignedInConfig(configJSON, s.certsDir)
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		appendLogLine(s.logs, "[worker] sing-box self-signed cert setup failed: "+err.Error())
		return err
	}

	isRunning, _ := s.Status()
	if isRunning && !s.dryRun {
		if oldBytes, readErr := os.ReadFile(s.configPath); readErr == nil && bytes.Equal(oldBytes, []byte(resolved)) {
			s.mu.Lock()
			s.lastError = ""
			s.mu.Unlock()
			return nil
		}
	}

	return s.applyValidatedConfig(b, resolved)
}

func (s *SingboxSupervisor) Restart() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := os.Stat(s.configPath); err != nil {
		return nil // No active sing-box config; nothing to reload
	}
	return s.startLocked(s.procBinding(), true)
}

func (s *SingboxSupervisor) Stop() {
	s.processRuntime.stop(s.procBinding())
}

func (s *SingboxSupervisor) Status() (running bool, lastError string) {
	return s.processRuntime.status(s.procBinding())
}

func (s *SingboxSupervisor) UptimeSec() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.startedAt.IsZero() {
		return 0
	}
	if d := time.Since(s.startedAt); d > 0 {
		return uint64(d.Seconds())
	}
	return 0
}

func singboxAssetSuffix(goos, goarch string) (suffix string, isZip bool, err error) {
	suffix, isZip, err = releaseutil.SingboxAssetSuffix(goos, goarch, releaseutil.SingboxAssetOptions{})
	if err != nil {
		return "", false, fmt.Errorf("unsupported platform %s/%s for sing-box auto-upgrade", goos, goarch)
	}
	return suffix, isZip, nil
}

func (s *SingboxSupervisor) UpgradeSingbox(ctx context.Context, proxyPrefix string) (string, error) {
	suffix, isZip, err := singboxAssetSuffix(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	downloadClient := &http.Client{Timeout: 90 * time.Second}
	releaseURL := "https://api.github.com/repos/" + releaseutil.RepoSingBox + "/releases/latest"
	req, err := newDownloadRequest(ctx, releaseURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := downloadClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch sing-box release metadata failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fetch sing-box release HTTP %d", resp.StatusCode)
	}

	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return "", fmt.Errorf("decode sing-box release JSON failed: %w", err)
	}

	tagName := strings.TrimSpace(rel.TagName)
	verNoV := strings.TrimPrefix(tagName, "v")
	exactName := ""
	if verNoV != "" {
		exactName = "sing-box-" + verNoV + "-" + suffix
	}

	var assetName, downloadURL string
	for _, a := range rel.Assets {
		if exactName != "" && a.Name == exactName && a.BrowserDownloadURL != "" {
			assetName = a.Name
			downloadURL = a.BrowserDownloadURL
			break
		}
	}
	if downloadURL == "" {
		for _, a := range rel.Assets {
			lowerName := strings.ToLower(a.Name)
			if strings.HasSuffix(lowerName, "-"+suffix) &&
				!strings.Contains(lowerName, "musl") &&
				!strings.Contains(lowerName, "legacy") &&
				a.BrowserDownloadURL != "" {
				assetName = a.Name
				downloadURL = a.BrowserDownloadURL
				break
			}
		}
	}
	if downloadURL == "" {
		return "", fmt.Errorf("no matching sing-box release asset for %s (tag=%s)", suffix, tagName)
	}

	appendLogLine(s.logs, fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
	dlReq, err := newDownloadRequest(ctx, downloadURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	dlResp, err := downloadClient.Do(dlReq)
	if err != nil {
		return "", fmt.Errorf("download sing-box archive failed: %w", err)
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		return "", fmt.Errorf("download sing-box archive HTTP %d from %s", dlResp.StatusCode, dlReq.URL.String())
	}

	tmpArch, err := os.CreateTemp("", "mihub-singbox-*")
	if err != nil {
		return "", err
	}
	tmpArchPath := tmpArch.Name()
	defer os.Remove(tmpArchPath)

	size, err := io.Copy(tmpArch, io.LimitReader(dlResp.Body, 256<<20))
	if closeErr := tmpArch.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", fmt.Errorf("save sing-box archive failed: %w", err)
	}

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

	tmpBin := targetPath + ".new"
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

	if err := s.swapBinaryAndRestart(s.procBinding(), tmpBin, targetPath, "replace sing-box binary failed", "upgraded sing-box but failed restart"); err != nil {
		return "", err
	}

	_, ver := s.Installed()
	if ver == "" {
		ver = tagName
	}
	appendLogLine(s.logs, fmt.Sprintf("[worker] upgraded sing-box to %s (%s)", ver, targetPath))
	return ver, nil
}
