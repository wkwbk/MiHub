package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/singboxcfg"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

// SingboxSupervisor manages on-demand lifecycle of the sing-box process (started only when Hysteria2/TUIC inbounds exist).
type SingboxSupervisor struct {
	mu           sync.Mutex
	bin          string
	configPath   string
	certsDir     string
	masterBase   string
	workerToken  string
	dryRun       bool
	logs         *sysmon.RingLog
	cmd          *exec.Cmd
	waitDone     chan struct{}
	running      bool
	lastError    string
	startupGrace     time.Duration
	cachedVerPath    string
	cachedVerModTime time.Time
	cachedVersion    string
	validateFn       func(binPath, cfgPath string) error
	commandFn        func(ctx context.Context, binPath string, args ...string) *exec.Cmd
}

func (s *SingboxSupervisor) gracePeriod() time.Duration {
	if s.startupGrace > 0 {
		return s.startupGrace
	}
	return defaultStartupGrace
}

func (s *SingboxSupervisor) lastGoodPath() string {
	return s.configPath + ".last-good"
}

func (s *SingboxSupervisor) newCommand(ctx context.Context, binPath string, args ...string) *exec.Cmd {
	if s.commandFn != nil {
		return s.commandFn(ctx, binPath, args...)
	}
	if ctx != nil {
		return exec.CommandContext(ctx, binPath, args...)
	}
	return exec.Command(binPath, args...)
}

func (s *SingboxSupervisor) validateConfigLocked(binPath, cfgPath string) error {
	if s.validateFn != nil {
		return s.validateFn(binPath, cfgPath)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := s.newCommand(ctx, binPath, "check", "-c", cfgPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := trimCmdOutput(out)
		if detail != "" {
			return fmt.Errorf("%w (%s)", err, detail)
		}
		return err
	}
	return nil
}

func (s *SingboxSupervisor) currentBin() string {
	s.mu.Lock()
	bin := s.bin
	s.mu.Unlock()
	return bin
}

func (s *SingboxSupervisor) Installed() (bool, string) {
	bin := s.currentBin()
	if strings.TrimSpace(bin) == "" {
		return false, ""
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return false, ""
	}
	fi, statErr := os.Stat(path)
	if statErr == nil {
		s.mu.Lock()
		if s.cachedVerPath == path && s.cachedVerModTime.Equal(fi.ModTime()) && s.cachedVersion != "" {
			cached := s.cachedVersion
			s.mu.Unlock()
			return true, cached
		}
		s.mu.Unlock()
	}

	verCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := s.newCommand(verCtx, path, "version").Output()
	if err != nil {
		return true, "unknown"
	}
	ver := parseCoreVersion(string(out))
	if ver == "" {
		return true, "unknown"
	}
	if statErr == nil {
		s.mu.Lock()
		s.cachedVerPath = path
		s.cachedVerModTime = fi.ModTime()
		s.cachedVersion = ver
		s.mu.Unlock()
	}
	return true, ver
}

// ApplyConfig writes sing-box config (resolving local self-signed certs if needed), validates it,
// rolls back to last-known-good on startup crash, or stops sing-box cleanly if configJSON is empty.
func (s *SingboxSupervisor) ApplyConfig(configJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	trimmed := strings.TrimSpace(configJSON)
	if trimmed == "" {
		s.stopLocked()
		s.lastError = ""
		_ = os.Remove(s.configPath)
		_ = os.Remove(s.lastGoodPath())
		return nil
	}

	resolved, err := singboxcfg.ResolveSelfSignedInConfig(configJSON, s.certsDir)
	if err != nil {
		s.lastError = err.Error()
		s.logs.AppendLine("[worker] sing-box self-signed cert setup failed: " + err.Error())
		return err
	}

	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		s.lastError = err.Error()
		return err
	}
	tmp := candidateTempPath(s.configPath)
	if err := os.WriteFile(tmp, []byte(resolved), 0o600); err != nil {
		s.lastError = err.Error()
		return err
	}

	if !s.dryRun && strings.TrimSpace(s.bin) != "" {
		if binPath, err := exec.LookPath(s.bin); err == nil {
			if valErr := s.validateConfigLocked(binPath, tmp); valErr != nil {
				_ = os.Remove(tmp)
				s.lastError = fmt.Sprintf("sing-box config validation failed (kept previous config): %v", valErr)
				log.Printf("[worker] %s", s.lastError)
				s.logs.AppendLine("[worker] " + s.lastError)
				return valErr
			}
		}
	}

	hadPrev := false
	if _, err := os.Stat(s.configPath); err == nil {
		if copyErr := copyFileAtomic(s.configPath, s.lastGoodPath(), 0o600); copyErr == nil {
			hadPrev = true
		}
	}

	if err := os.Rename(tmp, s.configPath); err != nil {
		_ = os.Remove(tmp)
		s.lastError = err.Error()
		return err
	}
	msg := fmt.Sprintf("wrote sing-box config to %s (%d bytes)", s.configPath, len(resolved))
	log.Printf("[worker] %s", msg)
	s.logs.AppendLine("[worker] " + msg)

	startErr := s.startLocked(true)
	if startErr != nil {
		if hadPrev {
			s.logs.AppendLine("[worker] sing-box startup failed; rolling back to last-known-good config")
			if restoreErr := copyFileAtomic(s.lastGoodPath(), s.configPath, 0o600); restoreErr != nil {
				s.lastError = fmt.Sprintf("sing-box config failed startup (%v); rollback restore failed (%v)", startErr, restoreErr)
				s.logs.AppendLine("[worker] " + s.lastError)
				return startErr
			}
			if rbErr := s.startLocked(true); rbErr == nil {
				s.lastError = fmt.Sprintf("sing-box config failed startup and rolled back to last-known-good: %v", startErr)
			} else {
				s.lastError = fmt.Sprintf("sing-box config failed startup (%v); rollback also failed (%v)", startErr, rbErr)
			}
			log.Printf("[worker] %s", s.lastError)
			s.logs.AppendLine("[worker] " + s.lastError)
		}
		return startErr
	}

	_ = copyFileAtomic(s.configPath, s.lastGoodPath(), 0o600)
	return nil
}

func (s *SingboxSupervisor) startLocked(waitStartup bool) error {
	if s.dryRun {
		s.lastError = ""
		s.running = false
		s.logs.AppendLine("[worker] dry-run mode enabled; skipping sing-box process launch")
		return nil
	}

	if strings.TrimSpace(s.bin) == "" {
		s.lastError = "sing-box binary path is empty; config saved only"
		s.running = false
		s.logs.AppendLine("[worker] " + s.lastError)
		return nil
	}

	binPath, err := exec.LookPath(s.bin)
	if err != nil {
		s.lastError = fmt.Sprintf("sing-box binary %q not found; config saved only", s.bin)
		s.running = false
		s.logs.AppendLine("[worker] " + s.lastError)
		return nil
	}

	s.stopLocked()

	cmd := s.newCommand(nil, binPath, "run", "-c", s.configPath)
	cmd.Stdout = io.MultiWriter(os.Stdout, s.logs)
	cmd.Stderr = io.MultiWriter(os.Stderr, s.logs)
	if err := cmd.Start(); err != nil {
		s.lastError = err.Error()
		s.logs.AppendLine("[worker] failed to start sing-box: " + err.Error())
		return err
	}
	exited := make(chan error, 1)
	waitDone := make(chan struct{})
	s.cmd = cmd
	s.waitDone = waitDone
	s.running = true
	s.lastError = ""
	startMsg := fmt.Sprintf("started sing-box (pid=%d)", cmd.Process.Pid)
	log.Printf("[worker] %s", startMsg)
	s.logs.AppendLine("[worker] " + startMsg)

	go func(c *exec.Cmd, done chan struct{}) {
		err := c.Wait()
		exited <- err // notify before acquiring s.mu so waitStartup never deadlocks
		close(done)
		s.mu.Lock()
		if s.cmd == c {
			s.running = false
			if err != nil {
				s.lastError = fmt.Sprintf("sing-box exited: %v", err)
				s.logs.AppendLine("[worker] " + s.lastError)
			}
		}
		s.mu.Unlock()
	}(cmd, waitDone)

	if waitStartup {
		select {
		case exitErr := <-exited:
			s.cmd = nil
			s.waitDone = nil
			s.running = false
			if exitErr != nil {
				s.lastError = fmt.Sprintf("sing-box exited during startup: %v", exitErr)
			} else {
				s.lastError = "sing-box exited unexpectedly during startup"
			}
			s.logs.AppendLine("[worker] " + s.lastError)
			return fmt.Errorf("%s", s.lastError)
		case <-time.After(s.gracePeriod()):
			return nil
		}
	}

	return nil
}

func (s *SingboxSupervisor) stopLocked() {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		if s.waitDone != nil {
			<-s.waitDone
		} else {
			_, _ = s.cmd.Process.Wait()
		}
		s.cmd = nil
		s.waitDone = nil
		s.running = false
		s.logs.AppendLine("[worker] stopped sing-box")
	}
}

func (s *SingboxSupervisor) Restart() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := os.Stat(s.configPath); err != nil {
		return nil // No active sing-box config; nothing to reload
	}
	return s.startLocked(true)
}

func (s *SingboxSupervisor) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *SingboxSupervisor) Status() (running bool, lastError string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running, s.lastError
}

func singboxAssetSuffix(goos, goarch string) (suffix string, isZip bool, err error) {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return "linux-amd64.tar.gz", false, nil
		case "arm64":
			return "linux-arm64.tar.gz", false, nil
		}
	case "windows":
		switch goarch {
		case "amd64":
			return "windows-amd64.zip", true, nil
		case "arm64":
			return "windows-arm64.zip", true, nil
		}
	case "darwin":
		switch goarch {
		case "amd64":
			return "darwin-amd64.tar.gz", false, nil
		case "arm64":
			return "darwin-arm64.tar.gz", false, nil
		}
	}
	return "", false, fmt.Errorf("unsupported platform %s/%s for sing-box auto-upgrade", goos, goarch)
}

func (s *SingboxSupervisor) UpgradeSingbox(ctx context.Context, proxyPrefix string) (string, error) {
	suffix, isZip, err := singboxAssetSuffix(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	downloadClient := &http.Client{Timeout: 90 * time.Second}
	releaseURL := "https://api.github.com/repos/SagerNet/sing-box/releases/latest"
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

	s.logs.AppendLine(fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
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
		if err := extractBinFromZip(tmpArchPath, wantBin, tmpBin, size); err != nil {
			_ = os.Remove(tmpBin)
			return "", err
		}
	} else {
		if err := extractBinFromTarGz(tmpArchPath, wantBin, tmpBin); err != nil {
			_ = os.Remove(tmpBin)
			return "", err
		}
	}

	s.mu.Lock()
	s.stopLocked()
	if err := os.Rename(tmpBin, targetPath); err != nil {
		_ = os.Remove(tmpBin)
		s.mu.Unlock()
		return "", fmt.Errorf("replace sing-box binary failed: %w", err)
	}
	s.bin = targetPath
	s.cachedVerPath = ""
	s.cachedVerModTime = time.Time{}
	s.cachedVersion = ""
	if _, err := os.Stat(s.configPath); err == nil && !s.dryRun {
		if err := s.startLocked(true); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("upgraded sing-box but failed restart: %w", err)
		}
	}
	s.mu.Unlock()

	_, ver := s.Installed()
	if ver == "" {
		ver = tagName
	}
	s.logs.AppendLine(fmt.Sprintf("[worker] upgraded sing-box to %s (%s)", ver, targetPath))
	return ver, nil
}

func extractBinFromZip(archivePath, wantBin, dstPath string, size int64) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip (%d bytes) failed: %w", size, err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !strings.EqualFold(filepath.Base(f.Name), wantBin) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		outFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(outFile, io.LimitReader(rc, 256<<20))
		_ = rc.Close()
		_ = outFile.Close()
		return copyErr
	}
	return fmt.Errorf("%s not found in zip archive", wantBin)
}

func extractBinFromTarGz(archivePath, wantBin, dstPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open gzip failed: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry failed: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if !strings.EqualFold(filepath.Base(hdr.Name), wantBin) {
			continue
		}
		outFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(outFile, io.LimitReader(tr, 256<<20))
		_ = outFile.Close()
		return copyErr
	}
	return fmt.Errorf("%s not found in tar.gz archive", wantBin)
}
