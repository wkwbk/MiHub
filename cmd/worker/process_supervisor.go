package main

import (
	"bytes"
	"context"
	"errors"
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
	defaultStartupGrace    = 1200 * time.Millisecond
	installedNegCacheTTL   = 30 * time.Second
	defaultProbeTimeout    = 15 * time.Second
	defaultProbeBaseDelay  = 5 * time.Second
	maxProbeBackoff        = 5 * time.Minute
	defaultValidateTimeout = 30 * time.Second
)

type binaryFingerprint struct {
	path    string
	size    int64
	modTime time.Time
}

type processRuntime struct {
	applyMu sync.Mutex
	mu      sync.Mutex

	bin              string
	configPath       string
	masterBase       string
	workerToken      string
	dryRun           bool
	logs             *sysmon.RingLog
	running          bool
	startupGrace     time.Duration
	validateTimeout  time.Duration
	probeTimeout     time.Duration
	probeBaseBackoff time.Duration
	nowFn            func() time.Time
	onVersionChanged func()
	validateFn       func(binPath, cfgPath string) error
	commandFn        func(ctx context.Context, binPath string, args ...string) *exec.Cmd

	coreName     string
	processLabel string
	writeLabel   string
	validateArgs func(cfgPath string) []string
	emptyBinMsg  string
	stopLogMsg   string

	cmd             *exec.Cmd
	waitDone        chan struct{}
	startedAt       time.Time
	lastError       string
	cachedBin       string
	cachedInstalled bool
	cachedNegAt     time.Time
	cachedFP        binaryFingerprint
	verifiedFP      binaryFingerprint
	verifiedVersion string
	probeInFlight   bool
	probeFailCount  int
	probeNextRetry  time.Time
	probeCancel     context.CancelFunc
	probeStopping   bool
	probeWG         sync.WaitGroup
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

func logOutputWriter(std io.Writer, logs *sysmon.RingLog, extra ...io.Writer) io.Writer {
	writers := make([]io.Writer, 0, 2+len(extra))
	if std != nil {
		writers = append(writers, std)
	}
	if logs != nil {
		writers = append(writers, logs)
	}
	for _, w := range extra {
		if w != nil {
			writers = append(writers, w)
		}
	}
	if len(writers) == 0 {
		return io.Discard
	}
	if len(writers) == 1 {
		return writers[0]
	}
	return io.MultiWriter(writers...)
}

const (
	bannerSniffMaxLines = 8
	bannerSniffMaxBytes = 4096
)

type bannerVersionSniffer struct {
	mu        sync.Mutex
	coreName  string
	onFound   func(string)
	buf       []byte
	linesSeen int
	bytesSeen int
	done      bool
}

func newBannerVersionSniffer(coreName string, onFound func(string)) *bannerVersionSniffer {
	return &bannerVersionSniffer{
		coreName: coreName,
		onFound:  onFound,
	}
}

func (s *bannerVersionSniffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return len(p), nil
	}
	rem := bannerSniffMaxBytes - s.bytesSeen
	if rem > 0 {
		chunk := p
		if len(chunk) > rem {
			chunk = chunk[:rem]
		}
		s.buf = append(s.buf, chunk...)
		s.bytesSeen += len(chunk)
	}
	for {
		idx := bytes.IndexByte(s.buf, '\n')
		if idx < 0 {
			break
		}
		line := string(s.buf[:idx])
		s.buf = s.buf[idx+1:]
		s.linesSeen++
		if ver := parseCoreBannerVersion(s.coreName, line); ver != "" {
			s.done = true
			s.buf = nil
			cb := s.onFound
			s.mu.Unlock()
			if cb != nil {
				cb(ver)
			}
			return len(p), nil
		}
		if s.linesSeen >= bannerSniffMaxLines {
			s.done = true
			s.buf = nil
			s.mu.Unlock()
			return len(p), nil
		}
	}
	if s.bytesSeen >= bannerSniffMaxBytes {
		if ver := parseCoreBannerVersion(s.coreName, string(s.buf)); ver != "" {
			s.done = true
			s.buf = nil
			cb := s.onFound
			s.mu.Unlock()
			if cb != nil {
				cb(ver)
			}
			return len(p), nil
		}
		s.done = true
		s.buf = nil
	}
	s.mu.Unlock()
	return len(p), nil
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

var strippedChildEnvPrefixes = []string{
	"GOMEMLIMIT=",
	"GOGC=",
	"GODEBUG=",
	"GOMAXPROCS=",
}

// sanitizedChildEnv strips Go runtime tuning variables meant for the worker agent
// so child data-plane cores (xray / sing-box) run with their own default memory/GC limits.
func sanitizedChildEnv(base []string) []string {
	out := make([]string, 0, len(base))
	for _, entry := range base {
		upper := strings.ToUpper(entry)
		stripped := false
		for _, prefix := range strippedChildEnvPrefixes {
			if strings.HasPrefix(upper, prefix) {
				stripped = true
				break
			}
		}
		if !stripped {
			out = append(out, entry)
		}
	}
	return out
}

func (r *processRuntime) newCommand(ctx context.Context, binPath string, args ...string) *exec.Cmd {
	if r.commandFn != nil {
		return r.commandFn(ctx, binPath, args...)
	}
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, binPath, args...)
	} else {
		cmd = exec.Command(binPath, args...)
	}
	cmd.Env = sanitizedChildEnv(os.Environ())
	return cmd
}

type transientConfigError struct {
	err error
}

func (e *transientConfigError) Error() string {
	if e == nil || e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *transientConfigError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func markTransientConfigError(err error) error {
	if err == nil || isTransientConfigError(err) {
		return err
	}
	return &transientConfigError{err: err}
}

func isTransientConfigError(err error) bool {
	var t *transientConfigError
	return errors.As(err, &t)
}

func isTransientStartupError(err error, detail string) bool {
	if err == nil {
		return false
	}
	if isTransientConfigError(err) {
		return true
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == -1 {
		return true
	}
	combined := strings.ToLower(err.Error() + " " + detail)
	for _, marker := range []string{"signal:", "timed out", "timeout", "address already in use"} {
		if strings.Contains(combined, marker) {
			return true
		}
	}
	return false
}

type stagedConfig struct {
	tmpPath       string
	configContent string
	unchanged     bool
	stopOnly      bool
}

func (s *stagedConfig) Cleanup() {
	if s != nil && s.tmpPath != "" {
		_ = os.Remove(s.tmpPath)
		s.tmpPath = ""
	}
}

func (r *processRuntime) validateConfig(binPath, cfgPath string) error {
	if r.validateFn != nil {
		return r.validateFn(binPath, cfgPath)
	}
	timeout := r.validateTimeout
	if timeout <= 0 {
		timeout = defaultValidateTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := r.newCommand(ctx, binPath, r.validateArgs(cfgPath)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := trimCmdOutput(out)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			if detail != "" {
				return markTransientConfigError(fmt.Errorf("%s config validation timed out after %s (%s)", r.coreName, timeout, detail))
			}
			return markTransientConfigError(fmt.Errorf("%s config validation timed out after %s", r.coreName, timeout))
		}
		wrapped := err
		if detail != "" {
			wrapped = fmt.Errorf("%w (%s)", err, detail)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == -1 {
			return markTransientConfigError(wrapped)
		}
		return wrapped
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

func (r *processRuntime) now() time.Time {
	if r.nowFn != nil {
		return r.nowFn()
	}
	return time.Now()
}

func (r *processRuntime) getProbeTimeout() time.Duration {
	if r.probeTimeout > 0 {
		return r.probeTimeout
	}
	return defaultProbeTimeout
}

func (r *processRuntime) getProbeBaseBackoff() time.Duration {
	if r.probeBaseBackoff > 0 {
		return r.probeBaseBackoff
	}
	return defaultProbeBaseDelay
}

func computeProbeBackoff(base time.Duration, attempt int) time.Duration {
	if base <= 0 {
		base = defaultProbeBaseDelay
	}
	delay := base
	for i := 1; i < attempt; i++ {
		if delay >= maxProbeBackoff/3 {
			return maxProbeBackoff
		}
		delay *= 3
	}
	if delay > maxProbeBackoff {
		return maxProbeBackoff
	}
	return delay
}

func (r *processRuntime) Installed() (bool, string) {
	bin := strings.TrimSpace(r.currentBin())
	if bin == "" {
		return false, ""
	}

	now := r.now()
	r.mu.Lock()
	if r.cachedBin == bin {
		if !r.cachedInstalled && now.Sub(r.cachedNegAt) < installedNegCacheTTL {
			r.mu.Unlock()
			return false, ""
		}
		if r.cachedInstalled && r.cachedFP.path != "" {
			cachedFP := r.cachedFP
			verifiedFP := r.verifiedFP
			verifiedVer := r.verifiedVersion
			r.mu.Unlock()
			if fi, statErr := os.Stat(cachedFP.path); statErr == nil && fi.Size() == cachedFP.size && fi.ModTime().Equal(cachedFP.modTime) {
				if verifiedFP == cachedFP && verifiedVer != "" {
					return true, verifiedVer
				}
				r.mu.Lock()
				if r.cachedBin == bin && r.cachedInstalled && r.cachedFP == cachedFP {
					if r.verifiedFP == cachedFP && r.verifiedVersion != "" {
						v := r.verifiedVersion
						r.mu.Unlock()
						return true, v
					}
					r.maybeStartAsyncProbeLocked(cachedFP)
				}
				r.mu.Unlock()
				return true, ""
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
		r.cachedNegAt = r.now()
		r.cachedFP = binaryFingerprint{}
		r.verifiedFP = binaryFingerprint{}
		r.verifiedVersion = ""
		r.probeFailCount = 0
		r.probeNextRetry = time.Time{}
		r.mu.Unlock()
		return false, ""
	}
	fi, statErr := os.Stat(path)
	if statErr != nil {
		return true, ""
	}
	fp := binaryFingerprint{
		path:    path,
		size:    fi.Size(),
		modTime: fi.ModTime(),
	}

	r.mu.Lock()
	r.cachedBin = bin
	r.cachedInstalled = true
	r.cachedNegAt = time.Time{}
	r.cachedFP = fp
	if r.verifiedFP == fp && r.verifiedVersion != "" {
		cached := r.verifiedVersion
		r.mu.Unlock()
		return true, cached
	}
	if r.verifiedFP != fp {
		r.verifiedFP = binaryFingerprint{}
		r.verifiedVersion = ""
		r.probeFailCount = 0
		r.probeNextRetry = time.Time{}
	}
	r.maybeStartAsyncProbeLocked(fp)
	r.mu.Unlock()
	return true, ""
}

func (r *processRuntime) maybeStartAsyncProbeLocked(fp binaryFingerprint) {
	if r.probeStopping || r.probeInFlight || fp.path == "" {
		return
	}
	now := r.now()
	if !r.probeNextRetry.IsZero() && now.Before(r.probeNextRetry) {
		return
	}
	r.probeInFlight = true
	pCtx, cancel := context.WithTimeout(context.Background(), r.getProbeTimeout())
	r.probeCancel = cancel
	r.probeWG.Add(1)
	go func() {
		defer r.probeWG.Done()
		defer cancel()
		_, _ = r.probeBinaryVersion(pCtx, fp, true)
	}()
}

func (r *processRuntime) probeBinaryVersion(ctx context.Context, fp binaryFingerprint, isAsync bool) (string, error) {
	out, err := r.newCommand(ctx, fp.path, "version").Output()
	parsed := ""
	if err == nil {
		parsed = parseCoreVersion(string(out))
		if parsed == "" {
			err = fmt.Errorf("empty version output")
		}
	}

	if err == nil {
		r.mu.Lock()
		changed := false
		if r.cachedFP.path == "" || r.cachedFP == fp {
			changed = r.verifiedFP != fp || r.verifiedVersion != parsed
			r.verifiedFP = fp
			r.verifiedVersion = parsed
			r.probeFailCount = 0
			r.probeNextRetry = time.Time{}
		}
		if isAsync {
			r.probeInFlight = false
			r.probeCancel = nil
		}
		cb := r.onVersionChanged
		r.mu.Unlock()
		if changed && cb != nil {
			cb()
		}
		return parsed, nil
	}

	reason := err.Error()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		reason = fmt.Sprintf("timed out after %s", r.getProbeTimeout())
	}

	r.mu.Lock()
	r.probeFailCount++
	attempt := r.probeFailCount
	delay := computeProbeBackoff(r.getProbeBaseBackoff(), attempt)
	r.probeNextRetry = r.now().Add(delay)
	if isAsync {
		r.probeInFlight = false
		r.probeCancel = nil
	}
	r.mu.Unlock()

	if !errors.Is(ctx.Err(), context.Canceled) {
		logWorkerLine(r.logs, fmt.Sprintf("[worker] warn: probe %s version failed (attempt %d, retry in %s): %s", r.coreName, attempt, delay.Round(time.Second), reason))
	}
	return "", err
}

// RefreshVersion performs an explicit synchronous version probe for the active binary.
func (r *processRuntime) RefreshVersion(ctx context.Context) (bool, string) {
	bin := strings.TrimSpace(r.currentBin())
	if bin == "" {
		return false, ""
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		r.mu.Lock()
		r.cachedBin = bin
		r.cachedInstalled = false
		r.cachedNegAt = r.now()
		r.cachedFP = binaryFingerprint{}
		r.verifiedFP = binaryFingerprint{}
		r.verifiedVersion = ""
		r.mu.Unlock()
		return false, ""
	}
	fi, statErr := os.Stat(path)
	if statErr != nil {
		return true, ""
	}
	fp := binaryFingerprint{
		path:    path,
		size:    fi.Size(),
		modTime: fi.ModTime(),
	}
	r.mu.Lock()
	r.cachedBin = bin
	r.cachedInstalled = true
	r.cachedNegAt = time.Time{}
	r.cachedFP = fp
	r.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	pCtx, cancel := context.WithTimeout(ctx, r.getProbeTimeout())
	defer cancel()
	ver, probeErr := r.probeBinaryVersion(pCtx, fp, false)
	if probeErr != nil {
		return true, ""
	}
	return true, ver
}

func (r *processRuntime) observeVersion(binPath, ver string) {
	if strings.TrimSpace(binPath) == "" || strings.TrimSpace(ver) == "" {
		return
	}
	fi, err := os.Stat(binPath)
	if err != nil {
		return
	}
	fp := binaryFingerprint{
		path:    binPath,
		size:    fi.Size(),
		modTime: fi.ModTime(),
	}
	r.mu.Lock()
	if r.cachedFP.path != "" && r.cachedFP != fp {
		r.mu.Unlock()
		return
	}
	r.cachedInstalled = true
	r.cachedNegAt = time.Time{}
	r.cachedFP = fp
	changed := r.verifiedFP != fp || r.verifiedVersion != ver
	r.verifiedFP = fp
	r.verifiedVersion = ver
	r.probeFailCount = 0
	r.probeNextRetry = time.Time{}
	cb := r.onVersionChanged
	r.mu.Unlock()
	if changed && cb != nil {
		cb()
	}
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
	sniffer := newBannerVersionSniffer(r.coreName, func(ver string) {
		r.observeVersion(binPath, ver)
	})
	cmd.Stdout = logOutputWriter(os.Stdout, r.logs, sniffer)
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
					appendLogLine(r.logs, "[worker] "+r.lastError)
					return fmt.Errorf("%s exited during startup: %w", r.coreName, exitErr)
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

func (r *processRuntime) commitStagedConfig(tmp, configContent string) error {
	if tmp == "" {
		var err error
		tmp, err = r.writeTempCandidateConfig(configContent)
		if err != nil {
			r.mu.Lock()
			r.lastError = err.Error()
			r.mu.Unlock()
			return err
		}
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
		lastErrBeforeRollback := r.lastError
		if hadPrev {
			appendLogLine(r.logs, fmt.Sprintf("[worker] %s startup failed; rolling back to last-known-good config", r.coreName))
			if restoreErr := releaseutil.AtomicInstallFile(r.lastGoodPath(), r.configPath, 0o600); restoreErr != nil {
				r.lastError = fmt.Sprintf("%s config failed startup (%v); rollback restore failed (%v)", r.coreName, startErr, restoreErr)
				appendLogLine(r.logs, "[worker] "+r.lastError)
				if isTransientStartupError(startErr, lastErrBeforeRollback) {
					return markTransientConfigError(startErr)
				}
				return startErr
			}
			if rbErr := r.startLocked(true); rbErr == nil {
				r.lastError = fmt.Sprintf("%s config failed startup and rolled back to last-known-good: %v", r.coreName, startErr)
			} else {
				r.lastError = fmt.Sprintf("%s config failed startup (%v); rollback also failed (%v)", r.coreName, startErr, rbErr)
			}
			logWorkerLine(r.logs, "[worker] "+r.lastError)
		}
		if isTransientStartupError(startErr, lastErrBeforeRollback) {
			return markTransientConfigError(startErr)
		}
		return startErr
	}

	_ = releaseutil.AtomicInstallFile(r.configPath, r.lastGoodPath(), 0o600)
	return nil
}

func (r *processRuntime) applyValidatedConfig(configContent string) error {
	tmp, err := r.stageAndValidateConfig(configContent)
	if err != nil {
		return err
	}
	return r.commitStagedConfig(tmp, configContent)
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
	r.cachedFP = binaryFingerprint{}
	r.verifiedFP = binaryFingerprint{}
	r.verifiedVersion = ""
	r.probeFailCount = 0
	r.probeNextRetry = time.Time{}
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
	r.probeStopping = true
	cancel := r.probeCancel
	r.stopLocked()
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	r.probeWG.Wait()
	r.mu.Lock()
	r.probeStopping = false
	r.mu.Unlock()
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
