package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/selfsigned"
	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

// XraySupervisor manages the lifecycle, configuration reload, and binary upgrade of xray-core.
type XraySupervisor struct {
	processRuntime
	xrayAPI   string
	certsDir  string
	hotDiffFn func(binPath, apiAddr string, ops []XrayClientDiffOp) error
}

func newXraySupervisor(bin, configPath, xrayAPI, masterBase, workerToken string, dryRun bool, logs *sysmon.RingLog) *XraySupervisor {
	defaultCertsDir := "./certs"
	if strings.TrimSpace(configPath) != "" {
		defaultCertsDir = filepath.Join(filepath.Dir(configPath), "certs")
	}
	return &XraySupervisor{
		processRuntime: processRuntime{
			bin:          bin,
			configPath:   configPath,
			masterBase:   masterBase,
			workerToken:  workerToken,
			dryRun:       dryRun,
			logs:         logs,
			coreName:     "xray",
			processLabel: "xray-core",
			writeLabel:   "Xray",
			validateArgs: func(cfgPath string) []string {
				return []string{"run", "-test", "-c", cfgPath}
			},
		},
		xrayAPI:  xrayAPI,
		certsDir: defaultCertsDir,
	}
}

// SetCertsDir configures the local certificates directory used for Worker-provisioned self-signed TLS certs.
func (s *XraySupervisor) SetCertsDir(dir string) {
	if s == nil {
		return
	}
	if clean := strings.TrimSpace(dir); clean != "" {
		s.certsDir = clean
	}
}

func (s *XraySupervisor) tryHotDiff(configJSON string) (bool, error) {
	isRunning, _ := s.Status()
	// Zero-downtime hot diff path: when Xray is already running and only inbound clients changed,
	// apply incremental mutations via Xray HandlerService without restarting the core process.
	if !isRunning || s.dryRun {
		return false, nil
	}
	oldBytes, readErr := os.ReadFile(s.configPath)
	if readErr != nil {
		return false, nil
	}
	if bytes.Equal(oldBytes, []byte(configJSON)) {
		s.mu.Lock()
		s.lastError = ""
		s.mu.Unlock()
		return true, nil
	}
	ops, canHot := ComputeXrayClientDiff(string(oldBytes), configJSON)
	if !canHot {
		return false, nil
	}
	s.mu.Lock()
	binPath, binErr := s.resolveBinaryLocked()
	s.mu.Unlock()
	if binErr != nil {
		return false, nil
	}
	if len(ops) == 0 {
		if wErr := releaseutil.AtomicWriteFile(s.configPath, []byte(configJSON), 0o600); wErr != nil {
			s.mu.Lock()
			s.lastError = wErr.Error()
			s.mu.Unlock()
			return true, wErr
		}
		_ = releaseutil.AtomicInstallFile(s.configPath, s.lastGoodPath(), 0o600)
		s.mu.Lock()
		s.lastError = ""
		s.mu.Unlock()
		return true, nil
	}
	if diffErr := s.applyHotDiff(binPath, ops); diffErr != nil {
		appendLogLine(s.logs, fmt.Sprintf("[worker] xray hot-diff fallback to full reload: %v", diffErr))
		return false, nil
	}
	if wErr := releaseutil.AtomicWriteFile(s.configPath, []byte(configJSON), 0o600); wErr != nil {
		s.mu.Lock()
		s.lastError = wErr.Error()
		s.mu.Unlock()
		return true, wErr
	}
	_ = releaseutil.AtomicInstallFile(s.configPath, s.lastGoodPath(), 0o600)
	s.mu.Lock()
	s.lastError = ""
	s.mu.Unlock()
	msg := fmt.Sprintf("hot-updated %d client change(s) without restarting xray-core", len(ops))
	logWorkerLine(s.logs, "[worker] "+msg)
	return true, nil
}

func (s *XraySupervisor) prepareConfigLocked(configJSON string, selfSignedDomains []string) (*stagedConfig, error) {
	if strings.TrimSpace(configJSON) == "" {
		return &stagedConfig{unchanged: true}, nil
	}
	resolved, err := selfsigned.ProvisionAndBind(configJSON, s.certsDir, selfSignedDomains)
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		appendLogLine(s.logs, "[worker] xray self-signed cert setup failed: "+err.Error())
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

// PrepareConfigWithSelfSigned provisions declared self-signed certs, binds placeholders, and validates candidate Xray config once.
func (s *XraySupervisor) PrepareConfigWithSelfSigned(configJSON string, selfSignedDomains []string) (*stagedConfig, error) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	return s.prepareConfigLocked(configJSON, selfSignedDomains)
}

// PrepareConfig stages and validates candidate Xray config once without mutating the running process.
func (s *XraySupervisor) PrepareConfig(configJSON string) (*stagedConfig, error) {
	return s.PrepareConfigWithSelfSigned(configJSON, nil)
}

// CommitPreparedConfig commits a previously prepared Xray config without repeating validation.
func (s *XraySupervisor) CommitPreparedConfig(sc *stagedConfig) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	if sc == nil || sc.unchanged {
		s.mu.Lock()
		s.lastError = ""
		s.mu.Unlock()
		return nil
	}
	defer sc.Cleanup()

	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return err
	}
	if handled, err := s.tryHotDiff(sc.configContent); handled {
		return err
	}
	tmp := sc.tmpPath
	sc.tmpPath = ""
	return s.commitStagedConfig(tmp, sc.configContent)
}

// ApplyConfigWithSelfSigned provisions declared self-signed certs, binds placeholders, and applies candidate Xray config.
func (s *XraySupervisor) ApplyConfigWithSelfSigned(configJSON string, selfSignedDomains []string) error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	resolved, err := selfsigned.ProvisionAndBind(configJSON, s.certsDir, selfSignedDomains)
	if err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		appendLogLine(s.logs, "[worker] xray self-signed cert setup failed: "+err.Error())
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o755); err != nil {
		s.mu.Lock()
		s.lastError = err.Error()
		s.mu.Unlock()
		return err
	}
	if handled, err := s.tryHotDiff(resolved); handled {
		return err
	}
	return s.applyValidatedConfig(resolved)
}

func (s *XraySupervisor) ApplyConfig(configJSON string) error {
	return s.ApplyConfigWithSelfSigned(configJSON, nil)
}

// PreflightConfig validates candidate Xray config without mutating the running process or saved files.
func (s *XraySupervisor) PreflightConfig(configJSON string) error {
	sc, err := s.PrepareConfig(configJSON)
	if err != nil {
		return err
	}
	sc.Cleanup()
	return nil
}

func (s *XraySupervisor) Restart() error {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.dryRun {
		appendLogLine(s.logs, "[worker] dry-run: simulated restart_xray")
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

var workerDownloadHTTPClient = netutil.NewPooledHTTPClient(90 * time.Second)

func (s *XraySupervisor) UpgradeXray(ctx context.Context, proxyPrefix string) (string, error) {
	assetName, err := releaseutil.XrayZipAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	releaseURL := "https://api.github.com/repos/" + releaseutil.RepoXray + "/releases/latest"
	downloadURL := "https://github.com/" + releaseutil.RepoXray + "/releases/latest/download/" + assetName
	dgstURL := downloadURL + ".dgst"
	tagName := "latest"

	if req, err := newDownloadRequest(ctx, releaseURL, proxyPrefix, s.masterBase, s.workerToken); err == nil {
		req.Header.Set("Accept", "application/vnd.github+json")
		if rel, err := releaseutil.FetchGitHubRelease(ctx, workerDownloadHTTPClient, req); err == nil {
			if rel.TagName != "" {
				tagName = rel.TagName
			}
			matchedDownload, matchedDgst, _ := releaseutil.SelectXrayReleaseAssets(rel, assetName)
			if matchedDownload != "" {
				downloadURL = matchedDownload
			}
			if matchedDgst != "" {
				dgstURL = matchedDgst
			}
		}
	}

	appendLogLine(s.logs, fmt.Sprintf("[worker] downloading %s (%s)...", assetName, tagName))
	dlReq, err := newDownloadRequest(ctx, downloadURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	tmpZipPath, _, err := releaseutil.DownloadRequestToTemp(ctx, workerDownloadHTTPClient, dlReq, "mihub-xray-*.zip", releaseutil.DefaultMaxDownloadBytes)
	if err != nil {
		return "", fmt.Errorf("download xray archive failed: %w", err)
	}
	defer os.Remove(tmpZipPath)

	dgstReq, err := newDownloadRequest(ctx, dgstURL, proxyPrefix, s.masterBase, s.workerToken)
	if err != nil {
		return "", err
	}
	dgstResp, err := workerDownloadHTTPClient.Do(dgstReq)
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

	targetPath := s.currentBin()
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

	tmpBinFile, err := os.CreateTemp(filepath.Dir(targetPath), filepath.Base(targetPath)+".new.*")
	if err != nil {
		return "", err
	}
	tmpBin := tmpBinFile.Name()
	_ = tmpBinFile.Close()
	if err := releaseutil.AtomicInstallFile(binSrc, tmpBin, 0o755); err != nil {
		_ = os.Remove(tmpBin)
		return "", err
	}

	s.applyMu.Lock()
	swapErr := s.swapBinaryAndRestart(tmpBin, targetPath, "replace xray binary failed", "upgraded binary but failed restart")
	s.applyMu.Unlock()
	if swapErr != nil {
		return "", swapErr
	}

	_, ver := s.RefreshVersion(ctx)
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
		xrayBin := s.currentBin()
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
		resp, err := workerDownloadHTTPClient.Do(req)
		if err != nil {
			cleanupStaged()
			return "", fmt.Errorf("download %s failed: %w", name, err)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			cleanupStaged()
			return "", fmt.Errorf("download %s HTTP %d", name, resp.StatusCode)
		}

		fOut, err := os.CreateTemp(assetDir, name+".new.*")
		if err != nil {
			_ = resp.Body.Close()
			cleanupStaged()
			return "", err
		}
		tmp := fOut.Name()
		if err := fOut.Chmod(0o644); err != nil {
			_ = resp.Body.Close()
			_ = fOut.Close()
			_ = os.Remove(tmp)
			cleanupStaged()
			return "", err
		}
		written, copyErr := io.Copy(fOut, io.LimitReader(resp.Body, 256<<20))
		_ = resp.Body.Close()
		syncErr := fOut.Sync()
		closeErr := fOut.Close()
		if copyErr != nil || syncErr != nil || closeErr != nil || written == 0 {
			_ = os.Remove(tmp)
			cleanupStaged()
			return "", fmt.Errorf("save %s failed (bytes=%d): %v / %v / %v", name, written, copyErr, syncErr, closeErr)
		}
		staged[name] = tmp
	}

	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	for _, name := range files {
		dst := filepath.Join(assetDir, name)
		bak := dst + ".bak"
		if _, err := os.Stat(dst); err == nil {
			if err := releaseutil.AtomicInstallFile(dst, bak, 0o644); err == nil {
				backups[name] = true
			}
		}
		if err := os.Rename(staged[name], dst); err != nil {
			_ = os.Remove(staged[name])
			for prevName, hadBak := range backups {
				if hadBak {
					_ = releaseutil.AtomicInstallFile(filepath.Join(assetDir, prevName+".bak"), filepath.Join(assetDir, prevName), 0o644)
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
				appendLogLine(s.logs, "[worker] xray restart failed after geodata update; rolling back geodata")
				for name, hadBak := range backups {
					if hadBak {
						_ = releaseutil.AtomicInstallFile(filepath.Join(assetDir, name+".bak"), filepath.Join(assetDir, name), 0o644)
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
	appendLogLine(s.logs, "[worker] "+msg)
	return msg, nil
}
