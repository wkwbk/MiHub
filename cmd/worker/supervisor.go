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

	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/releaseutil"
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
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return err
	}

	b := s.procBinding()
	isRunning, _ := s.Status()
	// Zero-downtime hot diff path: when Xray is already running and only inbound clients changed,
	// apply incremental mutations via Xray HandlerService without restarting the core process.
	if isRunning && !s.dryRun {
		if oldBytes, readErr := os.ReadFile(s.configPath); readErr == nil {
			if bytes.Equal(oldBytes, []byte(configJSON)) {
				s.mu.Lock()
				s.lastError = ""
				s.mu.Unlock()
				return nil
			}
			if ops, canHot := ComputeXrayClientDiff(string(oldBytes), configJSON); canHot {
				s.mu.Lock()
				binPath, binErr := s.resolveBinaryLocked(b)
				if binErr == nil {
					if len(ops) == 0 {
						tmpSame := candidateTempPath(s.configPath)
						if wErr := os.WriteFile(tmpSame, []byte(configJSON), 0o600); wErr == nil {
							_ = os.Rename(tmpSame, s.configPath)
							_ = copyFileAtomic(s.configPath, s.lastGoodPath(), 0o600)
						}
						s.lastError = ""
						s.mu.Unlock()
						return nil
					}
					if diffErr := s.applyHotDiffLocked(binPath, ops); diffErr == nil {
						tmpHot := candidateTempPath(s.configPath)
						if wErr := os.WriteFile(tmpHot, []byte(configJSON), 0o600); wErr != nil {
							s.lastError = wErr.Error()
							s.mu.Unlock()
							return wErr
						}
						if rErr := os.Rename(tmpHot, s.configPath); rErr != nil {
							_ = os.Remove(tmpHot)
							s.lastError = rErr.Error()
							s.mu.Unlock()
							return rErr
						}
						_ = copyFileAtomic(s.configPath, s.lastGoodPath(), 0o600)
						s.lastError = ""
						s.mu.Unlock()
						msg := fmt.Sprintf("hot-updated %d client change(s) without restarting xray-core", len(ops))
						logWorkerLine(s.logs, "[worker] "+msg)
						return nil
					} else {
						s.mu.Unlock()
						appendLogLine(s.logs, fmt.Sprintf("[worker] xray hot-diff fallback to full reload: %v", diffErr))
					}
				} else {
					s.mu.Unlock()
				}
			}
		}
	}

	return s.applyValidatedConfig(b, configJSON)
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
	return releaseutil.XrayZipAssetName(goos, goarch)
}

func (s *XraySupervisor) UpgradeXray(ctx context.Context, proxyPrefix string) (string, error) {
	assetName, err := xrayZipAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	downloadClient := &http.Client{Timeout: 90 * time.Second}
	releaseURL := "https://api.github.com/repos/" + releaseutil.RepoXray + "/releases/latest"
	downloadURL := "https://github.com/" + releaseutil.RepoXray + "/releases/latest/download/" + assetName
	dgstURL := downloadURL + ".dgst"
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
					explicitDgst := ""
					matchedDownload := ""
					for _, a := range rel.Assets {
						if a.Name == assetName && a.BrowserDownloadURL != "" {
							matchedDownload = a.BrowserDownloadURL
						} else if a.Name == assetName+".dgst" && a.BrowserDownloadURL != "" {
							explicitDgst = a.BrowserDownloadURL
						}
					}
					if matchedDownload != "" {
						downloadURL = matchedDownload
						dgstURL = matchedDownload + ".dgst"
					}
					if explicitDgst != "" {
						dgstURL = explicitDgst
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
		return "", fmt.Errorf("save xray archive (%d bytes) failed: %w", size, err)
	}

	dgstReq, err := newDownloadRequest(ctx, dgstURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	dgstResp, err := downloadClient.Do(dgstReq)
	if err != nil {
		return "", fmt.Errorf("download xray digest failed: %w", err)
	}
	dgstRaw, dgstReadErr := io.ReadAll(io.LimitReader(dgstResp.Body, 64<<10))
	_ = dgstResp.Body.Close()
	if dgstResp.StatusCode < 200 || dgstResp.StatusCode >= 300 {
		return "", fmt.Errorf("download xray digest HTTP %d from %s", dgstResp.StatusCode, dgstReq.URL.String())
	}
	if dgstReadErr != nil {
		return "", fmt.Errorf("read xray digest failed: %w", dgstReadErr)
	}
	expectedSHA, err := releaseutil.ParseDgstSHA256(string(dgstRaw))
	if err != nil {
		return "", fmt.Errorf("parse %s.dgst failed: %w", assetName, err)
	}
	if err := releaseutil.VerifyFileSHA256(tmpZipPath, expectedSHA); err != nil {
		return "", fmt.Errorf("verify %s SHA2-256 failed: %w", assetName, err)
	}
	appendLogLine(s.logs, fmt.Sprintf("[worker] verified SHA2-256 for %s", assetName))

	wantBin := "xray"
	if runtime.GOOS == "windows" {
		wantBin = "xray.exe"
	}

	tmpExtractDir, err := os.MkdirTemp("", "mihub-xray-ext-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpExtractDir)

	extracted, err := releaseutil.ExtractFilesFromZipToDir(tmpZipPath, tmpExtractDir, []string{wantBin, "geoip.dat", "geosite.dat"}, 0)
	if err != nil {
		return "", err
	}
	binSrc, ok := extracted[wantBin]
	if !ok {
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
	if os.MkdirAll(assetDir, 0o755) == nil {
		for _, datName := range []string{"geoip.dat", "geosite.dat"} {
			if srcPath, ok := extracted[datName]; ok {
				_ = releaseutil.AtomicInstallFile(srcPath, filepath.Join(assetDir, datName), 0o644)
			}
		}
	}

	tmpBin := targetPath + ".new"
	if err := releaseutil.AtomicInstallFile(binSrc, tmpBin, 0o755); err != nil {
		return "", err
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
		rawURL := "https://github.com/" + releaseutil.RepoV2RayRulesDat + "/releases/latest/download/" + name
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
