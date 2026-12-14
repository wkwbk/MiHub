package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/logging"
)

const (
	desktopLogFileName         = "desktop.log"
	fallbackDesktopLogFileName = "mihub-desktop.log"
)

var showNativeErrorDialogFunc = showNativeErrorDialog

func appendLogLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(line)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// writeFatalErrorLog appends a timestamped startup error entry to <dataDir>/desktop.log,
// falling back to <fallbackDir>/mihub-desktop.log when dataDir is unavailable or unwritable.
func writeFatalErrorLog(dataDir, fallbackDir, stage string, err error) string {
	errText := "unknown error"
	if err != nil {
		errText = err.Error()
	}
	line := fmt.Sprintf("[%s] [desktop] %s: %s\n", time.Now().Format("2006-01-02 15:04:05"), stage, errText)

	var candidates []string
	if trimmed := strings.TrimSpace(dataDir); trimmed != "" {
		candidates = append(candidates, filepath.Join(trimmed, desktopLogFileName))
	}
	if trimmed := strings.TrimSpace(fallbackDir); trimmed != "" {
		candidates = append(candidates, filepath.Join(trimmed, fallbackDesktopLogFileName))
	}

	for _, candidate := range candidates {
		if writeErr := appendLogLine(candidate, line); writeErr == nil {
			return candidate
		}
	}
	return ""
}

// formatFatalErrorMessage builds a user-facing Chinese error message for the native startup dialog.
func formatFatalErrorMessage(stage string, err error, logPath string) string {
	errText := "未知错误"
	if err != nil {
		errText = err.Error()
	}
	msg := fmt.Sprintf("%s：\n%s", stage, errText)
	if strings.TrimSpace(logPath) != "" {
		msg += fmt.Sprintf("\n\n详细日志已写入：\n%s", logPath)
	}
	return msg
}

// reportFatalError logs a startup error to stderr and disk, then displays a native error dialog.
func reportFatalError(dataDir, stage string, err error) {
	errText := ""
	if err != nil {
		errText = err.Error()
	}
	logging.Module("system").Error("desktop fatal error", "op", "desktop.fatal", "stage", stage, "err", errText)
	logPath := writeFatalErrorLog(dataDir, os.TempDir(), stage, err)
	showNativeErrorDialogFunc("MiHub 启动失败", formatFatalErrorMessage(stage, err, logPath))
}
