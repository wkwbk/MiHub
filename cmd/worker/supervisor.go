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
	"time"

	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

// XraySupervisor manages the lifecycle, configuration reload, and binary upgrade of xray-core.
type XraySupervisor struct {
	processRuntime
	xrayBin      string
	configPath   string
	xrayAPI      string
	masterBase   string
	workerToken  string
	dryRun       bool
	logs         *sysmon.RingLog
	running      bool
	startupGrace time.Duration
	validateFn   func(binPath, cfgPath string) error
	commandFn    func(ctx context.Context, binPath string, args ...string) *exec.Cmd
	hotDiffFn    func(binPath, apiAddr string, ops []XrayClientDiffOp) error
}

func (s *XraySupervisor) procBinding() processBinding {
	return processBinding{
		bin:          &s.xrayBin,
		configPath:   s.configPath,
		dryRun:       s.dryRun,
		logs:         s.logs,
		running:      &s.running,
		startupGrace: s.startupGrace,
		validateFn:   s.validateFn,
		commandFn:    s.commandFn,
		coreName:     "xray",
		processLabel: "xray-core",
		writeLabel:   "Xray",
		validateArgs: func(cfgPath string) []string {
			return []string{"run", "-test", "-c", cfgPath}
		},
	}
}

func (s *XraySupervisor) newCommand(ctx context.Context, binPath string, args ...string) *exec.Cmd {
	return s.processRuntime.newCommand(s.procBinding(), ctx, binPath, args...)
}

func (s *XraySupervisor) lastGoodPath() string {
	return s.processRuntime.lastGoodPath(s.procBinding())
}

func (s *XraySupervisor) currentXrayBin() string {
	return s.processRuntime.currentBin(s.procBinding())
}

func (s *XraySupervisor) Installed() (bool, string) {
	return s.processRuntime.installed(s.procBinding())
}

func (s *XraySupervisor) ApplyConfig(configJSON string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		s.lastError = err.Error()
		return err
	}

	b := s.procBinding()
	// Zero-downtime hot diff path: when Xray is already running and only inbound clients changed,
	// apply incremental mutations via Xray HandlerService without restarting the core process.
	if s.running && !s.dryRun {
		if oldBytes, readErr := os.ReadFile(s.configPath); readErr == nil {
			if ops, canHot := ComputeXrayClientDiff(string(oldBytes), configJSON); canHot {
				if binPath, binErr := s.resolveBinaryLocked(b); binErr == nil {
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
						appendLogLine(s.logs, "[worker] "+msg)
						return nil
					} else {
						appendLogLine(s.logs, fmt.Sprintf("[worker] xray hot-diff fallback to full reload: %v", diffErr))
					}
				}
			}
		}
	}

	return s.applyValidatedConfigLocked(b, configJSON)
}

func (s *XraySupervisor) Restart() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.dryRun {
		appendLogLine(s.logs, "[worker] dry-run: simulated restart_xray")
		return nil
	}
	if _, err := os.Stat(s.configPath); err != nil {
		return fmt.Errorf("config file missing at %s: %w", s.configPath, err)
	}
	b := s.procBinding()
	if _, err := s.resolveBinaryLocked(b); err != nil {
		return err
	}
	return s.startLocked(b, true)
}

func (s *XraySupervisor) Stop() {
	s.processRuntime.stop(s.procBinding())
}

func (s *XraySupervisor) Status() (running bool, lastError string) {
	return s.processRuntime.status(s.procBinding())
}

func (s *XraySupervisor) UptimeSec() uint64 {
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

	appendLogLine(s.logs, fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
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

	if err := s.swapBinaryAndRestart(s.procBinding(), tmpBin, targetPath, "replace xray binary failed", "upgraded binary but failed restart"); err != nil {
		return "", err
	}

	_, ver := s.Installed()
	if ver == "" {
		ver = tagName
	}
	appendLogLine(s.logs, fmt.Sprintf("[worker] upgraded xray-core to %s (%s)", ver, targetPath))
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
		appendLogLine(s.logs, fmt.Sprintf("[worker] downloading %s...", name))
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
	b := s.procBinding()
	if _, err := os.Stat(s.configPath); err == nil && !s.dryRun {
		if _, err := s.resolveBinaryLocked(b); err == nil {
			if err := s.startLocked(b, true); err != nil {
				appendLogLine(s.logs, "[worker] xray restart failed after geodata update; rolling back geodata")
				for name, hadBak := range backups {
					if hadBak {
						_ = copyFileAtomic(filepath.Join(assetDir, name+".bak"), filepath.Join(assetDir, name), 0o644)
					}
				}
				_ = s.startLocked(b, true)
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
	appendLogLine(s.logs, "[worker] "+msg)
	return msg, nil
}
