package main

import (
	"archive/zip"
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

	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

const defaultStartupGrace = 1200 * time.Millisecond

// XraySupervisor manages the lifecycle, configuration reload, and binary upgrade of xray-core.
type XraySupervisor struct {
	mu           sync.Mutex
	xrayBin      string
	configPath   string
	xrayAPI      string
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
	hotDiffFn        func(binPath, apiAddr string, ops []XrayClientDiffOp) error
}

func copyFileAtomic(src, dst string, perm os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func trimCmdOutput(out []byte) string {
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > 4 {
		lines = lines[len(lines)-4:]
	}
	joined := strings.TrimSpace(strings.Join(lines, " | "))
	if len(joined) > 300 {
		joined = "..." + joined[len(joined)-297:]
	}
	return joined
}

func (s *XraySupervisor) gracePeriod() time.Duration {
	if s.startupGrace > 0 {
		return s.startupGrace
	}
	return defaultStartupGrace
}

func (s *XraySupervisor) lastGoodPath() string {
	return s.configPath + ".last-good"
}

func candidateTempPath(configPath string) string {
	ext := filepath.Ext(configPath)
	if ext != "" {
		return strings.TrimSuffix(configPath, ext) + ".tmp" + ext
	}
	return configPath + ".tmp.json"
}

func (s *XraySupervisor) newCommand(ctx context.Context, binPath string, args ...string) *exec.Cmd {
	if s.commandFn != nil {
		return s.commandFn(ctx, binPath, args...)
	}
	if ctx != nil {
		return exec.CommandContext(ctx, binPath, args...)
	}
	return exec.Command(binPath, args...)
}

func (s *XraySupervisor) validateConfigLocked(binPath, cfgPath string) error {
	if s.validateFn != nil {
		return s.validateFn(binPath, cfgPath)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := s.newCommand(ctx, binPath, "run", "-test", "-c", cfgPath)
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

func (s *XraySupervisor) currentXrayBin() string {
	s.mu.Lock()
	bin := s.xrayBin
	s.mu.Unlock()
	return bin
}

func (s *XraySupervisor) Installed() (bool, string) {
	xrayBin := s.currentXrayBin()
	if xrayBin == "" {
		return false, ""
	}
	path, err := exec.LookPath(xrayBin)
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

func (s *XraySupervisor) ApplyConfig(configJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		s.lastError = err.Error()
		return err
	}

	// Zero-downtime hot diff path: when Xray is already running and only inbound clients changed,
	// apply incremental mutations via Xray HandlerService without restarting the core process.
	if s.running && !s.dryRun {
		if oldBytes, readErr := os.ReadFile(s.configPath); readErr == nil {
			if ops, canHot := ComputeXrayClientDiff(string(oldBytes), configJSON); canHot {
				if binPath, binErr := s.resolveBinaryLocked(); binErr == nil {
					if len(ops) == 0 {
						tmpSame := candidateTempPath(s.configPath)
						if wErr := os.WriteFile(tmpSame, []byte(configJSON), 0o600); wErr == nil {
							_ = os.Rename(tmpSame, s.configPath)
							_ = copyFileAtomic(s.configPath, s.lastGoodPath(), 0o600)
						}
						s.lastError = ""
						return nil
					}
					if diffErr := s.applyHotDiffLocked(binPath, ops); diffErr == nil {
						tmpHot := candidateTempPath(s.configPath)
						if wErr := os.WriteFile(tmpHot, []byte(configJSON), 0o600); wErr != nil {
							s.lastError = wErr.Error()
							return wErr
						}
						if rErr := os.Rename(tmpHot, s.configPath); rErr != nil {
							_ = os.Remove(tmpHot)
							s.lastError = rErr.Error()
							return rErr
						}
						_ = copyFileAtomic(s.configPath, s.lastGoodPath(), 0o600)
						s.lastError = ""
						msg := fmt.Sprintf("hot-updated %d client change(s) without restarting xray-core", len(ops))
						log.Printf("[worker] %s", msg)
						s.logs.AppendLine("[worker] " + msg)
						return nil
					} else {
						s.logs.AppendLine(fmt.Sprintf("[worker] xray hot-diff fallback to full reload: %v", diffErr))
					}
				}
			}
		}
	}

	tmp := candidateTempPath(s.configPath)
	if err := os.WriteFile(tmp, []byte(configJSON), 0o600); err != nil {
		s.lastError = err.Error()
		return err
	}

	if !s.dryRun {
		if binPath, err := s.resolveBinaryLocked(); err == nil {
			if valErr := s.validateConfigLocked(binPath, tmp); valErr != nil {
				_ = os.Remove(tmp)
				s.lastError = fmt.Sprintf("xray config validation failed (kept previous config): %v", valErr)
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
	msg := fmt.Sprintf("wrote Xray config to %s (%d bytes)", s.configPath, len(configJSON))
	log.Printf("[worker] %s", msg)
	s.logs.AppendLine("[worker] " + msg)

	startErr := s.startLocked(true)
	if startErr != nil {
		if hadPrev {
			s.logs.AppendLine("[worker] xray startup failed; rolling back to last-known-good config")
			if restoreErr := copyFileAtomic(s.lastGoodPath(), s.configPath, 0o600); restoreErr != nil {
				s.lastError = fmt.Sprintf("xray config failed startup (%v); rollback restore failed (%v)", startErr, restoreErr)
				s.logs.AppendLine("[worker] " + s.lastError)
				return startErr
			}
			if rbErr := s.startLocked(true); rbErr == nil {
				s.lastError = fmt.Sprintf("xray config failed startup and rolled back to last-known-good: %v", startErr)
			} else {
				s.lastError = fmt.Sprintf("xray config failed startup (%v); rollback also failed (%v)", startErr, rbErr)
			}
			log.Printf("[worker] %s", s.lastError)
			s.logs.AppendLine("[worker] " + s.lastError)
		}
		return startErr
	}

	_ = copyFileAtomic(s.configPath, s.lastGoodPath(), 0o600)
	return nil
}

func (s *XraySupervisor) stopLocked() {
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
	}
}

func (s *XraySupervisor) startLocked(waitStartup bool) error {
	if s.dryRun {
		s.lastError = ""
		s.running = false
		s.logs.AppendLine("[worker] dry-run mode enabled; skipping xray-core process launch")
		return nil
	}

	binPath, err := s.resolveBinaryLocked()
	if err != nil {
		s.lastError = fmt.Sprintf("xray binary %q not found; config saved only", s.xrayBin)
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
		s.logs.AppendLine("[worker] failed to start xray-core: " + err.Error())
		return err
	}
	exited := make(chan error, 1)
	waitDone := make(chan struct{})
	s.cmd = cmd
	s.waitDone = waitDone
	s.running = true
	s.lastError = ""
	startMsg := fmt.Sprintf("started xray-core (pid=%d)", cmd.Process.Pid)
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
				s.lastError = fmt.Sprintf("xray exited: %v", err)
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
				s.lastError = fmt.Sprintf("xray exited during startup: %v", exitErr)
			} else {
				s.lastError = "xray exited unexpectedly during startup"
			}
			s.logs.AppendLine("[worker] " + s.lastError)
			return fmt.Errorf("%s", s.lastError)
		case <-time.After(s.gracePeriod()):
			return nil
		}
	}

	return nil
}

func (s *XraySupervisor) resolveBinaryLocked() (string, error) {
	if s.xrayBin == "" {
		return "", fmt.Errorf("xray binary path is empty")
	}
	return exec.LookPath(s.xrayBin)
}

func (s *XraySupervisor) Restart() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.dryRun {
		s.logs.AppendLine("[worker] dry-run: simulated restart_xray")
		return nil
	}
	if _, err := os.Stat(s.configPath); err != nil {
		return fmt.Errorf("config file missing at %s: %w", s.configPath, err)
	}
	if _, err := s.resolveBinaryLocked(); err != nil {
		return err
	}
	return s.startLocked(true)
}

func (s *XraySupervisor) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *XraySupervisor) Status() (running bool, lastError string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running, s.lastError
}

func xrayZipAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64":
			return "Xray-linux-64.zip", nil
		case "arm64":
			return "Xray-linux-arm64-v8a.zip", nil
		case "386":
			return "Xray-linux-32.zip", nil
		case "arm":
			return "Xray-linux-arm32-v7a.zip", nil
		}
	case "windows":
		switch goarch {
		case "amd64":
			return "Xray-windows-64.zip", nil
		case "arm64":
			return "Xray-windows-arm64-v8a.zip", nil
		}
	case "darwin":
		switch goarch {
		case "amd64":
			return "Xray-macos-64.zip", nil
		case "arm64":
			return "Xray-macos-arm64-v8a.zip", nil
		}
	}
	return "", fmt.Errorf("unsupported platform %s/%s for Xray auto-upgrade", goos, goarch)
}

func applyGitHubProxyPrefix(rawURL, proxyPrefix string) string {
	prefix := strings.TrimSpace(proxyPrefix)
	if prefix == "" {
		return rawURL
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return prefix + rawURL
}

func newDownloadRequest(ctx context.Context, rawURL, proxyPrefix, masterBase, workerToken string) (*http.Request, error) {
	finalURL := applyGitHubProxyPrefix(rawURL, proxyPrefix)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, finalURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mihub-worker-agent")
	cleanMaster := strings.TrimRight(strings.TrimSpace(masterBase), "/")
	if cleanMaster != "" && strings.HasPrefix(finalURL, cleanMaster+"/") && strings.TrimSpace(workerToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(workerToken))
	}
	return req, nil
}

func (s *XraySupervisor) UpgradeXray(ctx context.Context, proxyPrefix string) (string, error) {
	assetName, err := xrayZipAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	downloadClient := &http.Client{Timeout: 90 * time.Second}
	releaseURL := "https://api.github.com/repos/XTLS/Xray-core/releases/latest"
	downloadURL := "https://github.com/XTLS/Xray-core/releases/latest/download/" + assetName
	tagName := "latest"

	if req, err := newDownloadRequest(ctx, releaseURL, proxyPrefix, s.masterBase, s.workerToken); err == nil {
		req.Header.Set("Accept", "application/vnd.github+json")
		if resp, err := downloadClient.Do(req); err == nil {
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				var rel struct {
					TagName string `json:"tag_name"`
					Assets  []struct {
						Name               string `json:"name"`
						BrowserDownloadURL string `json:"browser_download_url"`
					} `json:"assets"`
				}
				if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel) == nil {
					if rel.TagName != "" {
						tagName = rel.TagName
					}
					for _, a := range rel.Assets {
						if a.Name == assetName && a.BrowserDownloadURL != "" {
							downloadURL = a.BrowserDownloadURL
							break
						}
					}
				}
			}
			_ = resp.Body.Close()
		}
	}

	s.logs.AppendLine(fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
	dlReq, err := newDownloadRequest(ctx, downloadURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	dlResp, err := downloadClient.Do(dlReq)
	if err != nil {
		return "", fmt.Errorf("download xray archive failed: %w", err)
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		return "", fmt.Errorf("download xray archive HTTP %d from %s", dlResp.StatusCode, dlReq.URL.String())
	}

	tmpZip, err := os.CreateTemp("", "mihub-xray-*.zip")
	if err != nil {
		return "", err
	}
	tmpZipPath := tmpZip.Name()
	defer os.Remove(tmpZipPath)

	size, err := io.Copy(tmpZip, io.LimitReader(dlResp.Body, 256<<20))
	if closeErr := tmpZip.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", fmt.Errorf("save xray archive failed: %w", err)
	}

	zr, err := zip.OpenReader(tmpZipPath)
	if err != nil {
		return "", fmt.Errorf("open zip (%d bytes) failed: %w", size, err)
	}
	defer zr.Close()

	wantBin := "xray"
	if runtime.GOOS == "windows" {
		wantBin = "xray.exe"
	}
	var binEntry *zip.File
	geoEntries := make(map[string]*zip.File)
	for _, f := range zr.File {
		baseName := filepath.Base(f.Name)
		if strings.EqualFold(baseName, wantBin) {
			binEntry = f
		} else if strings.EqualFold(baseName, "geoip.dat") || strings.EqualFold(baseName, "geosite.dat") {
			geoEntries[strings.ToLower(baseName)] = f
		}
	}
	if binEntry == nil {
		return "", fmt.Errorf("%s not found in %s", wantBin, assetName)
	}

	targetPath := s.currentXrayBin()
	if resolved, err := exec.LookPath(targetPath); err == nil {
		targetPath = resolved
	} else if !filepath.IsAbs(targetPath) && !strings.ContainsRune(targetPath, filepath.Separator) {
		targetPath = filepath.Join(".", "data", "worker", "bin", wantBin)
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return "", err
	}

	// Also refresh geoip.dat / geosite.dat alongside xray or in XRAY_LOCATION_ASSET
	assetDir := strings.TrimSpace(os.Getenv("XRAY_LOCATION_ASSET"))
	if assetDir == "" {
		assetDir = filepath.Dir(targetPath)
	}
	if len(geoEntries) > 0 && os.MkdirAll(assetDir, 0o755) == nil {
		for name, entry := range geoEntries {
			dst := filepath.Join(assetDir, name)
			tmpDat := dst + ".new"
			if rc, err := entry.Open(); err == nil {
				if fOut, err := os.OpenFile(tmpDat, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
					_, copyDatErr := io.Copy(fOut, io.LimitReader(rc, 256<<20))
					_ = fOut.Close()
					if copyDatErr == nil {
						_ = os.Rename(tmpDat, dst)
					} else {
						_ = os.Remove(tmpDat)
					}
				}
				_ = rc.Close()
			}
		}
	}

	tmpBin := targetPath + ".new"
	rc, err := binEntry.Open()
	if err != nil {
		return "", err
	}
	outFile, err := os.OpenFile(tmpBin, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		_ = rc.Close()
		return "", err
	}
	_, copyErr := io.Copy(outFile, io.LimitReader(rc, 256<<20))
	_ = rc.Close()
	_ = outFile.Close()
	if copyErr != nil {
		_ = os.Remove(tmpBin)
		return "", copyErr
	}

	s.mu.Lock()
	s.stopLocked()
	if err := os.Rename(tmpBin, targetPath); err != nil {
		_ = os.Remove(tmpBin)
		s.mu.Unlock()
		return "", fmt.Errorf("replace xray binary failed: %w", err)
	}
	s.xrayBin = targetPath
	s.cachedVerPath = ""
	s.cachedVerModTime = time.Time{}
	s.cachedVersion = ""
	if _, err := os.Stat(s.configPath); err == nil && !s.dryRun {
		if err := s.startLocked(true); err != nil {
			s.mu.Unlock()
			return "", fmt.Errorf("upgraded binary but failed restart: %w", err)
		}
	}
	s.mu.Unlock()

	_, ver := s.Installed()
	if ver == "" {
		ver = tagName
	}
	s.logs.AppendLine(fmt.Sprintf("[worker] upgraded xray-core to %s (%s)", ver, targetPath))
	return ver, nil
}

// UpdateGeodata downloads fresh geoip.dat and geosite.dat files, backs up existing files,
// atomically swaps them in place, and rolls back if Xray fails to restart.
func (s *XraySupervisor) UpdateGeodata(ctx context.Context, proxyPrefix string) (string, error) {
	assetDir := strings.TrimSpace(os.Getenv("XRAY_LOCATION_ASSET"))
	if assetDir == "" {
		xrayBin := s.currentXrayBin()
		if resolved, err := exec.LookPath(xrayBin); err == nil {
			assetDir = filepath.Dir(resolved)
		} else if filepath.IsAbs(xrayBin) {
			assetDir = filepath.Dir(xrayBin)
		} else if runtime.GOOS == "linux" {
			assetDir = "/usr/local/share/xray"
		} else {
			assetDir = filepath.Join(".", "data", "worker", "bin")
		}
	}
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		return "", err
	}

	downloadClient := &http.Client{Timeout: 90 * time.Second}
	files := []string{"geoip.dat", "geosite.dat"}
	staged := make(map[string]string, len(files))
	backups := make(map[string]bool, len(files))

	cleanupStaged := func() {
		for _, p := range staged {
			_ = os.Remove(p)
		}
	}

	for _, name := range files {
		rawURL := "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/" + name
		s.logs.AppendLine(fmt.Sprintf("[worker] downloading %s...", name))
		req, err := newDownloadRequest(ctx, rawURL, proxyPrefix, s.masterBase, s.workerToken)
		if err != nil {
			cleanupStaged()
			return "", err
		}
		resp, err := downloadClient.Do(req)
		if err != nil {
			cleanupStaged()
			return "", fmt.Errorf("download %s failed: %w", name, err)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			cleanupStaged()
			return "", fmt.Errorf("download %s HTTP %d", name, resp.StatusCode)
		}

		dst := filepath.Join(assetDir, name)
		tmp := dst + ".new"
		fOut, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = resp.Body.Close()
			cleanupStaged()
			return "", err
		}
		written, copyErr := io.Copy(fOut, io.LimitReader(resp.Body, 256<<20))
		_ = resp.Body.Close()
		closeErr := fOut.Close()
		if copyErr != nil || closeErr != nil || written == 0 {
			_ = os.Remove(tmp)
			cleanupStaged()
			return "", fmt.Errorf("save %s failed (bytes=%d): %v / %v", name, written, copyErr, closeErr)
		}
		staged[name] = tmp
	}

	for _, name := range files {
		dst := filepath.Join(assetDir, name)
		bak := dst + ".bak"
		if _, err := os.Stat(dst); err == nil {
			if err := copyFileAtomic(dst, bak, 0o644); err == nil {
				backups[name] = true
			}
		}
		if err := os.Rename(staged[name], dst); err != nil {
			_ = os.Remove(staged[name])
			for prevName, hadBak := range backups {
				if hadBak {
					_ = copyFileAtomic(filepath.Join(assetDir, prevName+".bak"), filepath.Join(assetDir, prevName), 0o644)
				}
			}
			return "", fmt.Errorf("install %s failed: %w", name, err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.configPath); err == nil && !s.dryRun {
		if _, err := s.resolveBinaryLocked(); err == nil {
			if err := s.startLocked(true); err != nil {
				s.logs.AppendLine("[worker] xray restart failed after geodata update; rolling back geodata")
				for name, hadBak := range backups {
					if hadBak {
						_ = copyFileAtomic(filepath.Join(assetDir, name+".bak"), filepath.Join(assetDir, name), 0o644)
					}
				}
				_ = s.startLocked(true)
				return "", fmt.Errorf("geodata update broke xray startup (rolled back): %w", err)
			}
		}
	}

	for name, hadBak := range backups {
		if hadBak {
			_ = os.Remove(filepath.Join(assetDir, name+".bak"))
		}
	}
	msg := fmt.Sprintf("updated geoip.dat & geosite.dat in %s", assetDir)
	s.logs.AppendLine("[worker] " + msg)
	return msg, nil
}
