package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/sysmon"
	"github.com/wkwbk/MiHub/internal/logging"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const (
	defaultStartupGrace  = 1200 * time.Millisecond
	installedNegCacheTTL = 30 * time.Second
)

type processRuntime struct {
	applyMu sync.Mutex
	mu      sync.Mutex

	bin          string
	configPath   string
	masterBase   string
	workerToken  string
	dryRun       bool
	logs         *sysmon.RingLog
	running      bool
	startupGrace time.Duration
	validateFn   func(binPath, cfgPath string) error
	commandFn    func(ctx context.Context, binPath string, args ...string) *exec.Cmd

	coreName     string
	processLabel string
	writeLabel   string
	validateArgs func(cfgPath string) []string
	emptyBinMsg  string
	stopLogMsg   string

	cmd              *exec.Cmd
	waitDone         chan struct{}
	startedAt        time.Time
	lastError        string
	cachedBin        string
	cachedInstalled  bool
	cachedNegAt      time.Time
	cachedVerPath    string
	cachedVerModTime time.Time
	cachedVersion    string
}

func appendLogLine(logs *sysmon.RingLog, line string) {
	if logs != nil {
		logs.AppendLine(line)
	}
}

func logWorkerLine(logs *sysmon.RingLog, line string) {
	if logs != nil {
		logs.AppendLine(line)
		return
	}
	logging.Module("worker").Info(line)
}

func logOutputWriter(std io.Writer, logs *sysmon.RingLog) io.Writer {
	if logs == nil {
		return std
	}
	return io.MultiWriter(std, logs)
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

func newDownloadRequest(ctx context.Context, rawURL, proxyPrefix, masterBase, workerToken string) (*http.Request, error) {
	finalURL := releaseutil.ApplyGitHubProxyPrefix(rawURL, proxyPrefix)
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

func (r *processRuntime) gracePeriod() time.Duration {
	if r.startupGrace > 0 {
		return r.startupGrace
	}
	return defaultStartupGrace
}

func (r *processRuntime) lastGoodPath() string {
	return r.configPath + ".last-good"
}

func (r *processRuntime) newCommand(ctx context.Context, binPath string, args ...string) *exec.Cmd {
	if r.commandFn != nil {
		return r.commandFn(ctx, binPath, args...)
	}
	if ctx != nil {
		return exec.CommandContext(ctx, binPath, args...)
	}
	return exec.Command(binPath, args...)
}

func (r *processRuntime) validateConfig(binPath, cfgPath string) error {
	if r.validateFn != nil {
		return r.validateFn(binPath, cfgPath)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := r.newCommand(ctx, binPath, r.validateArgs(cfgPath)...)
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

func (r *processRuntime) currentBin() string {
	r.mu.Lock()
	bin := r.bin
	r.mu.Unlock()
	return bin
}

func (r *processRuntime) resolveBinaryLocked() (string, error) {
	if strings.TrimSpace(r.bin) == "" {
		return "", fmt.Errorf("%s binary path is empty", r.coreName)
	}
	return exec.LookPath(r.bin)
}

func (r *processRuntime) Installed() (bool, string) {
	bin := strings.TrimSpace(r.currentBin())
	if bin == "" {
		return false, ""
	}

	r.mu.Lock()
	if r.cachedBin == bin {
		if !r.cachedInstalled && time.Since(r.cachedNegAt) < installedNegCacheTTL {
			r.mu.Unlock()
			return false, ""
		}
		if r.cachedInstalled && r.cachedVerPath != "" && r.cachedVersion != "" {
			cachedPath := r.cachedVerPath
			cachedModTime := r.cachedVerModTime
			cachedVer := r.cachedVersion
			r.mu.Unlock()
			if fi, statErr := os.Stat(cachedPath); statErr == nil && fi.ModTime().Equal(cachedModTime) {
				return true, cachedVer
			}
		} else {
			r.mu.Unlock()
		}
	} else {
		r.mu.Unlock()
	}

	path, err := exec.LookPath(bin)
	if err != nil {
		r.mu.Lock()
		r.cachedBin = bin
		r.cachedInstalled = false
		r.cachedNegAt = time.Now()
		r.cachedVerPath = ""
		r.cachedVerModTime = time.Time{}
		r.cachedVersion = ""
		r.mu.Unlock()
		return false, ""
	}
	fi, statErr := os.Stat(path)
	if statErr == nil {
		r.mu.Lock()
		if r.cachedInstalled && r.cachedVerPath == path && r.cachedVerModTime.Equal(fi.ModTime()) && r.cachedVersion != "" {
			cached := r.cachedVersion
			r.cachedBin = bin
			r.mu.Unlock()
			return true, cached
		}
		r.mu.Unlock()
	}

	verCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := r.newCommand(verCtx, path, "version").Output()
	ver := "unknown"
	if err == nil {
		if parsed := parseCoreVersion(string(out)); parsed != "" {
			ver = parsed
		}
	}
	if statErr == nil {
		r.mu.Lock()
		r.cachedBin = bin
		r.cachedInstalled = true
		r.cachedNegAt = time.Time{}
		r.cachedVerPath = path
		r.cachedVerModTime = fi.ModTime()
		r.cachedVersion = ver
		r.mu.Unlock()
	}
	return true, ver
}

func (r *processRuntime) stopLocked() {
	if r.cmd != nil && r.cmd.Process != nil {
		terminateChildProcess(r.cmd, r.waitDone)
		r.cmd = nil
		r.waitDone = nil
		r.startedAt = time.Time{}
		r.running = false
		if r.stopLogMsg != "" {
			appendLogLine(r.logs, r.stopLogMsg)
		}
	}
}

func (r *processRuntime) startLocked(waitStartup bool) error {
	if r.dryRun {
		r.lastError = ""
		r.running = false
		appendLogLine(r.logs, fmt.Sprintf("[worker] dry-run mode enabled; skipping %s process launch", r.processLabel))
		return nil
	}

	if r.emptyBinMsg != "" && strings.TrimSpace(r.bin) == "" {
		r.lastError = r.emptyBinMsg
		r.running = false
		appendLogLine(r.logs, "[worker] "+r.lastError)
		return nil
	}

	binPath, err := r.resolveBinaryLocked()
	if err != nil {
		r.lastError = fmt.Sprintf("%s binary %q not found; config saved only", r.coreName, r.bin)
		r.running = false
		appendLogLine(r.logs, "[worker] "+r.lastError)
		return nil
	}

	r.stopLocked()

	cmd := r.newCommand(nil, binPath, "run", "-c", r.configPath)
	prepareChildCmd(cmd)
	cmd.Stdout = logOutputWriter(os.Stdout, r.logs)
	cmd.Stderr = logOutputWriter(os.Stderr, r.logs)
	if err := startChildCmd(cmd); err != nil {
		r.lastError = err.Error()
		appendLogLine(r.logs, fmt.Sprintf("[worker] failed to start %s: %s", r.processLabel, err.Error()))
		return err
	}
	exited := make(chan error, 1)
	waitDone := make(chan struct{})
	r.cmd = cmd
	r.waitDone = waitDone
	r.startedAt = time.Now()
	r.running = true
	r.lastError = ""
	startMsg := fmt.Sprintf("started %s (pid=%d)", r.processLabel, cmd.Process.Pid)
	logWorkerLine(r.logs, "[worker] "+startMsg)

	go func(c *exec.Cmd, done chan struct{}) {
		err := c.Wait()
		exited <- err // notify before acquiring r.mu so waitStartup never deadlocks
		close(done)
		r.mu.Lock()
		if r.cmd == c {
			r.running = false
			r.startedAt = time.Time{}
			if err != nil {
				r.lastError = fmt.Sprintf("%s exited: %v", r.coreName, err)
				appendLogLine(r.logs, "[worker] "+r.lastError)
			}
		}
		r.mu.Unlock()
	}(cmd, waitDone)

	if waitStartup {
		grace := r.gracePeriod()
		r.mu.Unlock()
		timer := time.NewTimer(grace)
		select {
		case exitErr := <-exited:
			timer.Stop()
			r.mu.Lock()
			if r.cmd == cmd {
				r.cmd = nil
				r.waitDone = nil
				r.startedAt = time.Time{}
				r.running = false
				if exitErr != nil {
					r.lastError = fmt.Sprintf("%s exited during startup: %v", r.coreName, exitErr)
				} else {
					r.lastError = fmt.Sprintf("%s exited unexpectedly during startup", r.coreName)
				}
				appendLogLine(r.logs, "[worker] "+r.lastError)
				return fmt.Errorf("%s", r.lastError)
			}
			err := fmt.Errorf("%s stopped during startup", r.coreName)
			r.lastError = err.Error()
			return err
		case <-timer.C:
			r.mu.Lock()
			if r.cmd != cmd {
				err := fmt.Errorf("%s stopped during startup", r.coreName)
				r.lastError = err.Error()
				return err
			}
			return nil
		}
	}

	return nil
}

func (r *processRuntime) writeTempCandidateConfig(configContent string) (string, error) {
	dir := filepath.Dir(r.configPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(r.configPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if ext == "" {
		ext = ".json"
	}
	f, err := os.CreateTemp(dir, stem+".tmp.*"+ext)
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return "", err
	}
	if _, err := f.WriteString(configContent); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	cleanup = false
	return tmp, nil
}

func (r *processRuntime) stageAndValidateConfig(configContent string) (string, error) {
	tmp, err := r.writeTempCandidateConfig(configContent)
	if err != nil {
		r.mu.Lock()
		r.lastError = err.Error()
		r.mu.Unlock()
		return "", err
	}

	// Run preflight validation subprocess outside r.mu so telemetry/Status()/Ping never stall.
	binName := r.currentBin()
	if !r.dryRun && strings.TrimSpace(binName) != "" {
		if binPath, err := exec.LookPath(binName); err == nil {
			if valErr := r.validateConfig(binPath, tmp); valErr != nil {
				_ = os.Remove(tmp)
				errMsg := fmt.Sprintf("%s config validation failed (kept previous config): %v", r.coreName, valErr)
				r.mu.Lock()
				r.lastError = errMsg
				r.mu.Unlock()
				logWorkerLine(r.logs, "[worker] "+errMsg)
				return "", valErr
			}
		}
	}
	return tmp, nil
}

func (r *processRuntime) preflightConfig(configContent string) error {
	tmp, err := r.stageAndValidateConfig(configContent)
	if err != nil {
		return err
	}
	_ = os.Remove(tmp)
	return nil
}

func (r *processRuntime) applyValidatedConfig(configContent string) error {
	tmp, err := r.stageAndValidateConfig(configContent)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	hadPrev := false
	if _, err := os.Stat(r.configPath); err == nil {
		if copyErr := releaseutil.AtomicInstallFile(r.configPath, r.lastGoodPath(), 0o600); copyErr == nil {
			hadPrev = true
		}
	}

	if err := os.Rename(tmp, r.configPath); err != nil {
		_ = os.Remove(tmp)
		r.lastError = err.Error()
		return err
	}
	msg := fmt.Sprintf("wrote %s config to %s (%d bytes)", r.writeLabel, r.configPath, len(configContent))
	logWorkerLine(r.logs, "[worker] "+msg)

	startErr := r.startLocked(true)
	if startErr != nil {
		if hadPrev {
			appendLogLine(r.logs, fmt.Sprintf("[worker] %s startup failed; rolling back to last-known-good config", r.coreName))
			if restoreErr := releaseutil.AtomicInstallFile(r.lastGoodPath(), r.configPath, 0o600); restoreErr != nil {
				r.lastError = fmt.Sprintf("%s config failed startup (%v); rollback restore failed (%v)", r.coreName, startErr, restoreErr)
				appendLogLine(r.logs, "[worker] "+r.lastError)
				return startErr
			}
			if rbErr := r.startLocked(true); rbErr == nil {
				r.lastError = fmt.Sprintf("%s config failed startup and rolled back to last-known-good: %v", r.coreName, startErr)
			} else {
				r.lastError = fmt.Sprintf("%s config failed startup (%v); rollback also failed (%v)", r.coreName, startErr, rbErr)
			}
			logWorkerLine(r.logs, "[worker] "+r.lastError)
		}
		return startErr
	}

	_ = releaseutil.AtomicInstallFile(r.configPath, r.lastGoodPath(), 0o600)
	return nil
}

func (r *processRuntime) swapBinaryAndRestart(tmpBin, targetPath, replaceErrPrefix, restartErrPrefix string) error {
	r.mu.Lock()
	r.stopLocked()
	if err := os.Rename(tmpBin, targetPath); err != nil {
		_ = os.Remove(tmpBin)
		r.mu.Unlock()
		return fmt.Errorf("%s: %w", replaceErrPrefix, err)
	}
	r.bin = targetPath
	r.cachedBin = ""
	r.cachedInstalled = false
	r.cachedNegAt = time.Time{}
	r.cachedVerPath = ""
	r.cachedVerModTime = time.Time{}
	r.cachedVersion = ""
	if _, err := os.Stat(r.configPath); err == nil && !r.dryRun {
		if err := r.startLocked(true); err != nil {
			r.mu.Unlock()
			return fmt.Errorf("%s: %w", restartErrPrefix, err)
		}
	}
	r.mu.Unlock()
	return nil
}

func (r *processRuntime) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
}

func (r *processRuntime) Status() (running bool, lastError string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running, r.lastError
}

func (r *processRuntime) UptimeSec() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running || r.startedAt.IsZero() {
		return 0
	}
	if d := time.Since(r.startedAt); d > 0 {
		return uint64(d.Seconds())
	}
	return 0
}
