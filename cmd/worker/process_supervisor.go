package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/sysmon"
)

const defaultStartupGrace = 1200 * time.Millisecond

type processRuntime struct {
	mu               sync.Mutex
	cmd              *exec.Cmd
	waitDone         chan struct{}
	startedAt        time.Time
	lastError        string
	cachedVerPath    string
	cachedVerModTime time.Time
	cachedVersion    string
}

type processBinding struct {
	bin          *string
	configPath   string
	dryRun       bool
	logs         *sysmon.RingLog
	running      *bool
	startupGrace time.Duration
	validateFn   func(binPath, cfgPath string) error
	commandFn    func(ctx context.Context, binPath string, args ...string) *exec.Cmd
	coreName     string
	processLabel string
	writeLabel   string
	validateArgs func(cfgPath string) []string
	emptyBinMsg  string
	stopLogMsg   string
}

func appendLogLine(logs *sysmon.RingLog, line string) {
	if logs != nil {
		logs.AppendLine(line)
	}
}

func logOutputWriter(std io.Writer, logs *sysmon.RingLog) io.Writer {
	if logs == nil {
		return std
	}
	return io.MultiWriter(std, logs)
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

func candidateTempPath(configPath string) string {
	ext := filepath.Ext(configPath)
	if ext != "" {
		return strings.TrimSuffix(configPath, ext) + ".tmp" + ext
	}
	return configPath + ".tmp.json"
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

func (r *processRuntime) gracePeriod(b processBinding) time.Duration {
	if b.startupGrace > 0 {
		return b.startupGrace
	}
	return defaultStartupGrace
}

func (r *processRuntime) lastGoodPath(b processBinding) string {
	return b.configPath + ".last-good"
}

func (r *processRuntime) newCommand(b processBinding, ctx context.Context, binPath string, args ...string) *exec.Cmd {
	if b.commandFn != nil {
		return b.commandFn(ctx, binPath, args...)
	}
	if ctx != nil {
		return exec.CommandContext(ctx, binPath, args...)
	}
	return exec.Command(binPath, args...)
}

func (r *processRuntime) validateConfigLocked(b processBinding, binPath, cfgPath string) error {
	if b.validateFn != nil {
		return b.validateFn(binPath, cfgPath)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := r.newCommand(b, ctx, binPath, b.validateArgs(cfgPath)...)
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

func (r *processRuntime) currentBin(b processBinding) string {
	r.mu.Lock()
	bin := *b.bin
	r.mu.Unlock()
	return bin
}

func (r *processRuntime) resolveBinaryLocked(b processBinding) (string, error) {
	if strings.TrimSpace(*b.bin) == "" {
		return "", fmt.Errorf("%s binary path is empty", b.coreName)
	}
	return exec.LookPath(*b.bin)
}

func (r *processRuntime) installed(b processBinding) (bool, string) {
	bin := r.currentBin(b)
	if strings.TrimSpace(bin) == "" {
		return false, ""
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return false, ""
	}
	fi, statErr := os.Stat(path)
	if statErr == nil {
		r.mu.Lock()
		if r.cachedVerPath == path && r.cachedVerModTime.Equal(fi.ModTime()) && r.cachedVersion != "" {
			cached := r.cachedVersion
			r.mu.Unlock()
			return true, cached
		}
		r.mu.Unlock()
	}

	verCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := r.newCommand(b, verCtx, path, "version").Output()
	if err != nil {
		return true, "unknown"
	}
	ver := parseCoreVersion(string(out))
	if ver == "" {
		return true, "unknown"
	}
	if statErr == nil {
		r.mu.Lock()
		r.cachedVerPath = path
		r.cachedVerModTime = fi.ModTime()
		r.cachedVersion = ver
		r.mu.Unlock()
	}
	return true, ver
}

func (r *processRuntime) stopLocked(b processBinding) {
	if r.cmd != nil && r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
		if r.waitDone != nil {
			<-r.waitDone
		} else {
			_, _ = r.cmd.Process.Wait()
		}
		r.cmd = nil
		r.waitDone = nil
		r.startedAt = time.Time{}
		*b.running = false
		if b.stopLogMsg != "" {
			appendLogLine(b.logs, b.stopLogMsg)
		}
	}
}

func (r *processRuntime) startLocked(b processBinding, waitStartup bool) error {
	if b.dryRun {
		r.lastError = ""
		*b.running = false
		appendLogLine(b.logs, fmt.Sprintf("[worker] dry-run mode enabled; skipping %s process launch", b.processLabel))
		return nil
	}

	if b.emptyBinMsg != "" && strings.TrimSpace(*b.bin) == "" {
		r.lastError = b.emptyBinMsg
		*b.running = false
		appendLogLine(b.logs, "[worker] "+r.lastError)
		return nil
	}

	binPath, err := r.resolveBinaryLocked(b)
	if err != nil {
		r.lastError = fmt.Sprintf("%s binary %q not found; config saved only", b.coreName, *b.bin)
		*b.running = false
		appendLogLine(b.logs, "[worker] "+r.lastError)
		return nil
	}

	r.stopLocked(b)

	cmd := r.newCommand(b, nil, binPath, "run", "-c", b.configPath)
	cmd.Stdout = logOutputWriter(os.Stdout, b.logs)
	cmd.Stderr = logOutputWriter(os.Stderr, b.logs)
	if err := cmd.Start(); err != nil {
		r.lastError = err.Error()
		appendLogLine(b.logs, fmt.Sprintf("[worker] failed to start %s: %s", b.processLabel, err.Error()))
		return err
	}
	exited := make(chan error, 1)
	waitDone := make(chan struct{})
	r.cmd = cmd
	r.waitDone = waitDone
	r.startedAt = time.Now()
	*b.running = true
	r.lastError = ""
	startMsg := fmt.Sprintf("started %s (pid=%d)", b.processLabel, cmd.Process.Pid)
	log.Printf("[worker] %s", startMsg)
	appendLogLine(b.logs, "[worker] "+startMsg)

	go func(c *exec.Cmd, done chan struct{}) {
		err := c.Wait()
		exited <- err // notify before acquiring r.mu so waitStartup never deadlocks
		close(done)
		r.mu.Lock()
		if r.cmd == c {
			*b.running = false
			r.startedAt = time.Time{}
			if err != nil {
				r.lastError = fmt.Sprintf("%s exited: %v", b.coreName, err)
				appendLogLine(b.logs, "[worker] "+r.lastError)
			}
		}
		r.mu.Unlock()
	}(cmd, waitDone)

	if waitStartup {
		select {
		case exitErr := <-exited:
			r.cmd = nil
			r.waitDone = nil
			r.startedAt = time.Time{}
			*b.running = false
			if exitErr != nil {
				r.lastError = fmt.Sprintf("%s exited during startup: %v", b.coreName, exitErr)
			} else {
				r.lastError = fmt.Sprintf("%s exited unexpectedly during startup", b.coreName)
			}
			appendLogLine(b.logs, "[worker] "+r.lastError)
			return fmt.Errorf("%s", r.lastError)
		case <-time.After(r.gracePeriod(b)):
			return nil
		}
	}

	return nil
}

func (r *processRuntime) applyValidatedConfigLocked(b processBinding, configContent string) error {
	if err := os.MkdirAll(filepath.Dir(b.configPath), 0o755); err != nil {
		r.lastError = err.Error()
		return err
	}
	tmp := candidateTempPath(b.configPath)
	if err := os.WriteFile(tmp, []byte(configContent), 0o600); err != nil {
		r.lastError = err.Error()
		return err
	}

	if !b.dryRun && strings.TrimSpace(*b.bin) != "" {
		if binPath, err := exec.LookPath(*b.bin); err == nil {
			if valErr := r.validateConfigLocked(b, binPath, tmp); valErr != nil {
				_ = os.Remove(tmp)
				r.lastError = fmt.Sprintf("%s config validation failed (kept previous config): %v", b.coreName, valErr)
				log.Printf("[worker] %s", r.lastError)
				appendLogLine(b.logs, "[worker] "+r.lastError)
				return valErr
			}
		}
	}

	hadPrev := false
	if _, err := os.Stat(b.configPath); err == nil {
		if copyErr := copyFileAtomic(b.configPath, r.lastGoodPath(b), 0o600); copyErr == nil {
			hadPrev = true
		}
	}

	if err := os.Rename(tmp, b.configPath); err != nil {
		_ = os.Remove(tmp)
		r.lastError = err.Error()
		return err
	}
	msg := fmt.Sprintf("wrote %s config to %s (%d bytes)", b.writeLabel, b.configPath, len(configContent))
	log.Printf("[worker] %s", msg)
	appendLogLine(b.logs, "[worker] "+msg)

	startErr := r.startLocked(b, true)
	if startErr != nil {
		if hadPrev {
			appendLogLine(b.logs, fmt.Sprintf("[worker] %s startup failed; rolling back to last-known-good config", b.coreName))
			if restoreErr := copyFileAtomic(r.lastGoodPath(b), b.configPath, 0o600); restoreErr != nil {
				r.lastError = fmt.Sprintf("%s config failed startup (%v); rollback restore failed (%v)", b.coreName, startErr, restoreErr)
				appendLogLine(b.logs, "[worker] "+r.lastError)
				return startErr
			}
			if rbErr := r.startLocked(b, true); rbErr == nil {
				r.lastError = fmt.Sprintf("%s config failed startup and rolled back to last-known-good: %v", b.coreName, startErr)
			} else {
				r.lastError = fmt.Sprintf("%s config failed startup (%v); rollback also failed (%v)", b.coreName, startErr, rbErr)
			}
			log.Printf("[worker] %s", r.lastError)
			appendLogLine(b.logs, "[worker] "+r.lastError)
		}
		return startErr
	}

	_ = copyFileAtomic(b.configPath, r.lastGoodPath(b), 0o600)
	return nil
}

func (r *processRuntime) swapBinaryAndRestart(b processBinding, tmpBin, targetPath, replaceErrPrefix, restartErrPrefix string) error {
	r.mu.Lock()
	r.stopLocked(b)
	if err := os.Rename(tmpBin, targetPath); err != nil {
		_ = os.Remove(tmpBin)
		r.mu.Unlock()
		return fmt.Errorf("%s: %w", replaceErrPrefix, err)
	}
	*b.bin = targetPath
	r.cachedVerPath = ""
	r.cachedVerModTime = time.Time{}
	r.cachedVersion = ""
	if _, err := os.Stat(b.configPath); err == nil && !b.dryRun {
		if err := r.startLocked(b, true); err != nil {
			r.mu.Unlock()
			return fmt.Errorf("%s: %w", restartErrPrefix, err)
		}
	}
	r.mu.Unlock()
	return nil
}

func (r *processRuntime) stop(b processBinding) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked(b)
}

func (r *processRuntime) status(b processBinding) (running bool, lastError string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return *b.running, r.lastError
}
