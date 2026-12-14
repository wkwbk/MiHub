package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultRingCapacity   = 2000
	defaultQueryLimit     = 200
	maxQueryLimit         = 1000
	subscriberBufferLimit = 256
)

// Manager coordinates structured slog logging, stdlib log bridging, rotating file output,
// an in-memory ring buffer, and live stream subscribers.
type Manager struct {
	levelVar   *slog.LevelVar
	format     string
	logHTTPAll atomic.Bool

	consoleMu  sync.Mutex
	consoleOut io.Writer
	fileWriter *RotatingFileWriter

	ringMu      sync.RWMutex
	disableRing bool
	ring        []Entry
	ringHead    int
	ringLen     int
	ringCap     int
	seq         uint64

	subMu  sync.Mutex
	subSeq uint64
	subs   map[uint64]chan Entry

	slogLogger   *slog.Logger
	bridgeWriter *stdBridgeWriter
	stdLogger    *log.Logger
}

// NewManager constructs a logging Manager from cfg.
func NewManager(cfg Config) (*Manager, error) {
	lvl := slog.LevelInfo
	if parsed, ok := ParseLevel(cfg.Level); ok {
		lvl = parsed
	}
	lv := &slog.LevelVar{}
	lv.Set(lvl)

	format := strings.ToLower(strings.TrimSpace(cfg.Format))
	if format != "json" {
		format = "text"
	}

	ringCap := cfg.BufferCap
	if cfg.DisableRingBuffer {
		ringCap = 0
	} else if ringCap <= 0 {
		ringCap = defaultRingCapacity
	}

	out := cfg.Output
	if out == nil {
		out = os.Stderr
	}

	var fw *RotatingFileWriter
	if !cfg.DisableFile && strings.TrimSpace(cfg.Dir) != "" {
		var err error
		fw, err = NewRotatingFileWriter(cfg.Dir, cfg.Filename, cfg.MaxFileSizeMB, cfg.MaxBackups, cfg.MaxAgeDays)
		if err != nil {
			return nil, err
		}
	}

	var ringInit []Entry
	if !cfg.DisableRingBuffer {
		ringInit = make([]Entry, 0, min(ringCap, 256))
	}

	m := &Manager{
		levelVar:    lv,
		format:      format,
		consoleOut:  out,
		fileWriter:  fw,
		disableRing: cfg.DisableRingBuffer,
		ring:        ringInit,
		ringCap:     ringCap,
		subs:        make(map[uint64]chan Entry),
	}
	m.logHTTPAll.Store(cfg.LogHTTPAll)
	m.slogLogger = slog.New(&managerHandler{mgr: m})
	m.bridgeWriter = &stdBridgeWriter{mgr: m}
	m.stdLogger = log.New(m.bridgeWriter, "", 0)
	return m, nil
}

// Module returns a child *slog.Logger pre-tagged with module=<name>.
func (m *Manager) Module(name string) *slog.Logger {
	return m.slogLogger.With("module", normalizeModule(name))
}

// StdLogger returns a *log.Logger that bridges legacy log.Printf calls into this Manager.
func (m *Manager) StdLogger() *log.Logger {
	return m.stdLogger
}

// InstallGlobal configures process-wide slog and standard log outputs to route through m.
// Only call this from main binaries (not inside concurrent unit tests).
func (m *Manager) InstallGlobal() {
	slog.SetDefault(m.slogLogger)
	log.SetFlags(0)
	log.SetOutput(m.bridgeWriter)
}

// Level returns the active minimum log level name (e.g. "info").
func (m *Manager) Level() string {
	return strings.ToLower(LevelName(m.levelVar.Level()))
}

// SetLevel updates the runtime minimum log level without restarting.
func (m *Manager) SetLevel(raw string) (string, error) {
	parsed, ok := ParseLevel(raw)
	if !ok {
		return "", fmt.Errorf("invalid log level %q (expected debug, info, warn, error)", raw)
	}
	m.levelVar.Set(parsed)
	return m.Level(), nil
}

// Format returns the configured output format ("text" or "json").
func (m *Manager) Format() string {
	return m.format
}

// LogHTTPAll reports whether 2xx/3xx HTTP requests are logged at INFO level.
func (m *Manager) LogHTTPAll() bool {
	return m.logHTTPAll.Load()
}

// SetLogHTTPAll toggles logging of all 2xx/3xx HTTP requests.
func (m *Manager) SetLogHTTPAll(enabled bool) {
	m.logHTTPAll.Store(enabled)
}

// DebugEnabled reports whether DEBUG logs are currently active.
func (m *Manager) DebugEnabled() bool {
	return m.levelVar.Level() <= slog.LevelDebug
}

// Close flushes and closes the rotating file writer (if any) and closes subscriber channels.
func (m *Manager) Close() error {
	m.subMu.Lock()
	for id, ch := range m.subs {
		delete(m.subs, id)
		close(ch)
	}
	m.subMu.Unlock()

	if m.fileWriter != nil {
		return m.fileWriter.Close()
	}
	return nil
}

func (m *Manager) ringAtLocked(i int) Entry {
	if len(m.ring) < m.ringCap {
		return m.ring[i]
	}
	return m.ring[(m.ringHead+i)%m.ringCap]
}

// ClearBuffer empties the in-memory ring buffer and releases entry references.
func (m *Manager) ClearBuffer() {
	m.ringMu.Lock()
	clear(m.ring)
	m.ring = m.ring[:0]
	m.ringHead = 0
	m.ringLen = 0
	m.ringMu.Unlock()
}

// Subscribe registers a live log stream listener and returns its ID, channel, and unsubscribe func.
func (m *Manager) Subscribe() (uint64, <-chan Entry, func()) {
	ch := make(chan Entry, subscriberBufferLimit)
	m.subMu.Lock()
	m.subSeq++
	id := m.subSeq
	m.subs[id] = ch
	m.subMu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			m.subMu.Lock()
			if existing, ok := m.subs[id]; ok {
				delete(m.subs, id)
				close(existing)
			}
			m.subMu.Unlock()
		})
	}
	return id, ch, unsub
}

// ListFiles lists active and rotated log files if file logging is enabled.
func (m *Manager) ListFiles() []LogFileInfo {
	if m.fileWriter == nil {
		return nil
	}
	return m.fileWriter.ListFiles()
}

// ResolveDownloadFile resolves a safe log file path for download.
func (m *Manager) ResolveDownloadFile(name string) (string, bool) {
	if m.fileWriter == nil {
		return "", false
	}
	return m.fileWriter.ResolveFilePath(name)
}

// HasFileOutput reports whether file logging is active.
func (m *Manager) HasFileOutput() bool {
	return m.fileWriter != nil
}

// FormatBufferText renders the current in-memory ring buffer chronologically as plain text.
func (m *Manager) FormatBufferText() []byte {
	m.ringMu.RLock()
	snapshot := make([]Entry, m.ringLen)
	for i := 0; i < m.ringLen; i++ {
		snapshot[i] = m.ringAtLocked(i)
	}
	m.ringMu.RUnlock()

	var buf bytes.Buffer
	for _, entry := range snapshot {
		buf.WriteString(formatEntryTextLine(entry))
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

// MatchesFilter checks whether an Entry matches level, module, reqID, and search filters.
func MatchesFilter(entry Entry, minLevel string, module string, reqID string, search string) bool {
	if strings.TrimSpace(minLevel) != "" {
		if wantLvl, ok := ParseLevel(minLevel); ok {
			gotLvl, _ := ParseLevel(entry.Level)
			if gotLvl < wantLvl {
				return false
			}
		}
	}
	if mod := strings.TrimSpace(module); mod != "" && !strings.EqualFold(mod, "all") {
		if !strings.EqualFold(entry.Module, mod) {
			return false
		}
	}
	if rid := strings.TrimSpace(reqID); rid != "" {
		if !strings.EqualFold(entry.ReqID, rid) {
			return false
		}
	}
	if q := strings.ToLower(strings.TrimSpace(search)); q != "" {
		if !entryContains(entry, q) {
			return false
		}
	}
	return true
}

func entryContains(entry Entry, lowerQuery string) bool {
	if strings.Contains(strings.ToLower(entry.Message), lowerQuery) ||
		strings.Contains(strings.ToLower(entry.Module), lowerQuery) ||
		strings.Contains(strings.ToLower(entry.ReqID), lowerQuery) ||
		strings.Contains(strings.ToLower(entry.Level), lowerQuery) {
		return true
	}
	if len(entry.Attrs) > 0 {
		if raw, err := json.Marshal(entry.Attrs); err == nil {
			if strings.Contains(strings.ToLower(string(raw)), lowerQuery) {
				return true
			}
		}
	}
	return false
}

// Query filters buffered log entries and returns newest-first results.
func (m *Manager) Query(opts QueryOptions) QueryResult {
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultQueryLimit
	}
	if limit > maxQueryLimit {
		limit = maxQueryLimit
	}

	m.ringMu.RLock()
	bufLen := m.ringLen
	matched := make([]Entry, 0, min(bufLen, limit))
	total := 0
	for i := bufLen - 1; i >= 0; i-- {
		e := m.ringAtLocked(i)
		if !MatchesFilter(e, opts.Level, opts.Module, opts.ReqID, opts.Search) {
			continue
		}
		total++
		if opts.BeforeSeq > 0 && e.Seq >= opts.BeforeSeq {
			continue
		}
		if len(matched) < limit {
			matched = append(matched, e)
		}
	}
	m.ringMu.RUnlock()

	hasMore := false
	if opts.BeforeSeq > 0 {
		// Check whether there were matching entries older than the last returned item.
		if len(matched) == limit {
			lastSeq := matched[len(matched)-1].Seq
			m.ringMu.RLock()
			for i := m.ringLen - 1; i >= 0; i-- {
				e := m.ringAtLocked(i)
				if e.Seq < lastSeq && MatchesFilter(e, opts.Level, opts.Module, opts.ReqID, opts.Search) {
					hasMore = true
					break
				}
			}
			m.ringMu.RUnlock()
		}
	} else {
		hasMore = total > len(matched)
	}

	logFile := ""
	if m.fileWriter != nil {
		logFile = m.fileWriter.ActivePath()
	}

	return QueryResult{
		Entries:    matched,
		Total:      total,
		HasMore:    hasMore,
		Level:      m.Level(),
		Format:     m.format,
		LogHTTPAll: m.LogHTTPAll(),
		LogFile:    logFile,
		BufferSize: bufLen,
		BufferCap:  m.ringCap,
		Files:      m.ListFiles(),
	}
}

func (m *Manager) emit(ts time.Time, level slog.Level, module, msg, reqID string, attrs map[string]any) {
	if level < m.levelVar.Level() {
		return
	}
	if ts.IsZero() {
		ts = time.Now()
	}
	if strings.TrimSpace(module) == "" {
		module = "system"
	}
	cleanMsg := ScrubText(msg, false, 2000)

	var cleanAttrs map[string]any
	if len(attrs) > 0 {
		cleanAttrs = make(map[string]any, len(attrs))
		for k, v := range attrs {
			cleanAttrs[k] = SanitizeValue(k, v)
		}
	}

	m.ringMu.Lock()
	m.seq++
	entry := Entry{
		Seq:     m.seq,
		Time:    ts.UTC().Format(time.RFC3339Nano),
		Level:   LevelName(level),
		Module:  module,
		Message: cleanMsg,
		ReqID:   strings.TrimSpace(reqID),
		Attrs:   cleanAttrs,
	}
	if !m.disableRing {
		if len(m.ring) < m.ringCap {
			m.ring = append(m.ring, entry)
			m.ringLen = len(m.ring)
		} else if m.ringCap > 0 {
			m.ring[m.ringHead] = entry
			m.ringHead = (m.ringHead + 1) % m.ringCap
			m.ringLen = m.ringCap
		}
	}
	m.ringMu.Unlock()

	var line []byte
	if m.format == "json" {
		if raw, err := json.Marshal(entry); err == nil {
			line = append(raw, '\n')
		}
	} else {
		line = []byte(formatEntryTextLineWithLocalTime(ts, entry) + "\n")
	}

	if len(line) > 0 {
		m.consoleMu.Lock()
		if m.consoleOut != nil {
			_, _ = m.consoleOut.Write(line)
		}
		m.consoleMu.Unlock()
		if m.fileWriter != nil {
			_, _ = m.fileWriter.Write(line)
		}
	}

	m.subMu.Lock()
	for _, ch := range m.subs {
		select {
		case ch <- entry:
		default:
		}
	}
	m.subMu.Unlock()
}

func formatEntryTextLine(entry Entry) string {
	ts, err := time.Parse(time.RFC3339Nano, entry.Time)
	if err != nil {
		ts = time.Now()
	}
	return formatEntryTextLineWithLocalTime(ts.Local(), entry)
}

func formatEntryTextLineWithLocalTime(ts time.Time, entry Entry) string {
	var b strings.Builder
	b.Grow(128)
	b.WriteString(ts.Local().Format("2006/01/02 15:04:05"))
	b.WriteString(" [")
	b.WriteString(entry.Level)
	b.WriteString("] [")
	b.WriteString(entry.Module)
	b.WriteString("] ")
	b.WriteString(entry.Message)

	if entry.ReqID != "" {
		b.WriteString(" req_id=")
		b.WriteString(entry.ReqID)
	}
	if len(entry.Attrs) > 0 {
		keys := make([]string, 0, len(entry.Attrs))
		for k := range entry.Attrs {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			b.WriteByte(' ')
			b.WriteString(k)
			b.WriteByte('=')
			b.WriteString(formatAttrValue(entry.Attrs[k]))
		}
	}
	return b.String()
}

func formatAttrValue(v any) string {
	if v == nil {
		return "null"
	}
	switch val := v.(type) {
	case string:
		if val == "" {
			return `""`
		}
		if strings.ContainsAny(val, " \t\n\r") {
			return strconv.Quote(val)
		}
		return val
	case bool:
		return strconv.FormatBool(val)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case uint64:
		return strconv.FormatUint(val, 10)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	default:
		if raw, err := json.Marshal(val); err == nil {
			return string(raw)
		}
		return fmt.Sprint(val)
	}
}

type managerHandler struct {
	mgr    *Manager
	attrs  []slog.Attr
	groups []string
}

func (h *managerHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.mgr.levelVar.Level()
}

func (h *managerHandler) Handle(ctx context.Context, r slog.Record) error {
	module := ""
	reqID := ReqIDFromContext(ctx)
	collected := make(map[string]any, len(h.attrs)+r.NumAttrs())

	processAttr := func(prefix string, a slog.Attr) {
		key := a.Key
		if key == "" {
			return
		}
		if prefix != "" {
			key = prefix + "." + key
		}
		val := a.Value.Resolve()
		if val.Kind() == slog.KindGroup {
			for _, ga := range val.Group() {
				collectedKey := key + "." + ga.Key
				if ga.Key == "" {
					continue
				}
				collected[collectedKey] = attrToAny(ga.Value)
			}
			return
		}
		switch key {
		case "module":
			if s := strings.TrimSpace(val.String()); s != "" {
				module = s
			}
		case "req_id", "reqId":
			if s := strings.TrimSpace(val.String()); s != "" {
				reqID = s
			}
		default:
			collected[key] = attrToAny(val)
		}
	}

	for _, a := range h.attrs {
		processAttr("", a)
	}
	prefix := strings.Join(h.groups, ".")
	r.Attrs(func(a slog.Attr) bool {
		processAttr(prefix, a)
		return true
	})

	if len(collected) == 0 {
		collected = nil
	}
	h.mgr.emit(r.Time, r.Level, module, r.Message, reqID, collected)
	return nil
}

func attrToAny(v slog.Value) any {
	v = v.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return v.String()
	case slog.KindInt64:
		return v.Int64()
	case slog.KindUint64:
		return v.Uint64()
	case slog.KindFloat64:
		return v.Float64()
	case slog.KindBool:
		return v.Bool()
	case slog.KindDuration:
		return v.Duration().String()
	case slog.KindTime:
		return v.Time().UTC().Format(time.RFC3339Nano)
	case slog.KindGroup:
		group := v.Group()
		out := make(map[string]any, len(group))
		for _, a := range group {
			if a.Key != "" {
				out[a.Key] = attrToAny(a.Value)
			}
		}
		return out
	default:
		return v.Any()
	}
}

func (h *managerHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cloned := make([]slog.Attr, len(h.attrs)+len(attrs))
	copy(cloned, h.attrs)
	prefix := strings.Join(h.groups, ".")
	for i, a := range attrs {
		if prefix != "" && a.Key != "" {
			a.Key = prefix + "." + a.Key
		}
		cloned[len(h.attrs)+i] = a
	}
	return &managerHandler{
		mgr:    h.mgr,
		attrs:  cloned,
		groups: append([]string(nil), h.groups...),
	}
}

func (h *managerHandler) WithGroup(name string) slog.Handler {
	if strings.TrimSpace(name) == "" {
		return h
	}
	groups := make([]string, len(h.groups)+1)
	copy(groups, h.groups)
	groups[len(h.groups)] = name
	return &managerHandler{
		mgr:    h.mgr,
		attrs:  append([]slog.Attr(nil), h.attrs...),
		groups: groups,
	}
}

type stdBridgeWriter struct {
	mgr     *Manager
	mu      sync.Mutex
	partial bytes.Buffer
}

func (w *stdBridgeWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.mu.Lock()
	var lines []string
	flushPartial := func(asNew bool) {
		line := strings.TrimSpace(w.partial.String())
		w.partial.Reset()
		if line == "" {
			return
		}
		if asNew || len(lines) == 0 || startsNewStdLogLine(line) {
			lines = append(lines, line)
		} else {
			lines[len(lines)-1] = lines[len(lines)-1] + " " + line
		}
	}

	firstLine := true
	for _, b := range p {
		if b == '\r' {
			continue
		}
		if b == '\n' {
			flushPartial(firstLine)
			firstLine = false
			continue
		}
		w.partial.WriteByte(b)
		if w.partial.Len() >= 8192 {
			flushPartial(firstLine)
			firstLine = false
		}
	}
	w.mu.Unlock()

	for _, line := range lines {
		w.emitStdLine(line)
	}
	return len(p), nil
}

func startsNewStdLogLine(line string) bool {
	if _, _, ok := parseStdTimestampPrefix(line); ok {
		return true
	}
	_, _, ok := parseStdModuleTag(line)
	return ok
}

func parseStdTimestampPrefix(rest string) (time.Time, string, bool) {
	if len(rest) >= 20 && rest[4] == '/' && rest[7] == '/' && rest[10] == ' ' && rest[13] == ':' && rest[16] == ':' {
		if parsed, err := time.ParseInLocation("2006/01/02 15:04:05", rest[:19], time.Local); err == nil {
			return parsed, strings.TrimSpace(rest[19:]), true
		}
	}
	return time.Time{}, rest, false
}

func parseStdModuleTag(rest string) (string, string, bool) {
	if strings.HasPrefix(rest, "[") {
		if end := strings.IndexByte(rest, ']'); end > 1 && end < 24 {
			tag := strings.TrimSpace(rest[1:end])
			if tag != "" && !strings.ContainsAny(tag, " \t") {
				return strings.ToLower(tag), strings.TrimSpace(rest[end+1:]), true
			}
		}
	}
	return "", rest, false
}

func (w *stdBridgeWriter) emitStdLine(line string) {
	ts := time.Now()
	rest := strings.TrimSpace(line)
	if parsed, trimmed, ok := parseStdTimestampPrefix(rest); ok {
		ts = parsed
		rest = trimmed
	}

	module := "std"
	if tag, trimmed, ok := parseStdModuleTag(rest); ok {
		module = tag
		rest = trimmed
	}

	level := inferStdLineLevel(module, rest)
	w.mgr.emit(ts, level, module, rest, "", nil)
}

func inferStdLineLevel(module, msg string) slog.Level {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if module == "panic" || strings.Contains(lower, "panic") {
		return slog.LevelError
	}
	if strings.HasPrefix(lower, "warn:") || strings.HasPrefix(lower, "warning:") || strings.HasPrefix(lower, "warn ") {
		return slog.LevelWarn
	}
	cleaned := lower
	for _, benign := range []string{"errors=0", "failed=0", "error=0", "err=<nil>", "err=nil"} {
		cleaned = strings.ReplaceAll(cleaned, benign, "")
	}
	if strings.Contains(cleaned, "failed") || strings.Contains(cleaned, "error") {
		return slog.LevelError
	}
	if strings.Contains(lower, "warn") {
		return slog.LevelWarn
	}
	return slog.LevelInfo
}
