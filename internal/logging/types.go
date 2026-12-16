package logging

import (
	"io"
	"log/slog"
	"strings"
)

// Entry represents a single structured log record stored in the ring buffer and emitted via WebSocket.
type Entry struct {
	Seq     uint64         `json:"seq"`
	Time    string         `json:"time"`
	Level   string         `json:"level"`
	Module  string         `json:"module"`
	Message string         `json:"message"`
	ReqID   string         `json:"reqId,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
}

// LogFileInfo describes a log file present in the configured log directory.
type LogFileInfo struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
	Current bool   `json:"current"`
}

// QueryOptions filters log entries stored in the in-memory ring buffer.
type QueryOptions struct {
	Level     string
	Module    string
	Search    string
	ReqID     string
	Limit     int
	BeforeSeq uint64
}

// QueryResult is the response payload returned for system log queries.
type QueryResult struct {
	Entries    []Entry       `json:"entries"`
	Total      int           `json:"total"`
	HasMore    bool          `json:"hasMore"`
	Level      string        `json:"level"`
	Format     string        `json:"format"`
	LogHTTPAll bool          `json:"logHttpAll"`
	LogFile    string        `json:"logFile,omitempty"`
	BufferSize int           `json:"bufferSize"`
	BufferCap  int           `json:"bufferCap"`
	Files      []LogFileInfo `json:"files,omitempty"`
}

// Config configures a logging Manager instance.
type Config struct {
	Level             string
	Format            string
	LogHTTPAll        bool
	Dir               string
	Filename          string
	MaxFileSizeMB     int
	MaxBackups        int
	MaxAgeDays        int
	BufferCap         int
	DisableRingBuffer bool
	Output            io.Writer
	DisableFile       bool
}

// ParseLevel converts a level string (debug, info, warn/warning, error) into slog.Level.
func ParseLevel(raw string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error", "err":
		return slog.LevelError, true
	default:
		return slog.LevelInfo, false
	}
}

// LevelName returns the canonical uppercase level string for slog.Level.
func LevelName(level slog.Level) string {
	switch {
	case level < slog.LevelInfo:
		return "DEBUG"
	case level < slog.LevelWarn:
		return "INFO"
	case level < slog.LevelError:
		return "WARN"
	default:
		return "ERROR"
	}
}
