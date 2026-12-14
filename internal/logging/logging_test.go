package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedactionAndNewlineSanitization(t *testing.T) {
	if IsSensitiveKey("has_token") || IsSensitiveKey("csrf_reason") || IsSensitiveKey("auth_method") {
		t.Fatalf("expected benign metadata keys not to be marked sensitive")
	}
	for _, k := range []string{"token", "workerToken", "password", "cookie", "Authorization", "api_key", "key_pem"} {
		if !IsSensitiveKey(k) {
			t.Fatalf("expected %q to be sensitive", k)
		}
	}

	var buf bytes.Buffer
	mgr, err := NewManager(Config{
		Level:       "debug",
		Format:      "text",
		DisableFile: true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	ctx := WithReqID(context.Background(), "req123abc")
	mgr.Module("auth").WarnContext(
		ctx,
		"login\nforged_line",
		"token", "super-secret-token",
		"has_token", true,
		"detail", "Authorization=Bearer abc.def.ghi&password=123456&ok=yes",
	)

	out := buf.String()
	if strings.Contains(out, "super-secret-token") || strings.Contains(out, "abc.def.ghi") || strings.Contains(out, "123456") {
		t.Fatalf("secret leaked in log output: %s", out)
	}
	if !strings.Contains(out, "has_token=true") || !strings.Contains(out, "req_id=req123abc") {
		t.Fatalf("expected benign attrs and req_id in output, got: %s", out)
	}
	if strings.Contains(strings.TrimSpace(out), "\n") {
		t.Fatalf("expected newline in message to be scrubbed into single line, got: %q", out)
	}
}

func TestTextFormatPreservesQuotesForCompatibility(t *testing.T) {
	var buf bytes.Buffer
	mgr, err := NewManager(Config{
		Level:       "info",
		Format:      "text",
		DisableFile: true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	mgr.StdLogger().Printf(`未检测到管理员密码，请先执行 "mihub-master init" 初始化`)
	want := `未检测到管理员密码，请先执行 "mihub-master init" 初始化`
	if !strings.Contains(buf.String(), want) {
		t.Fatalf("expected unescaped quotes in text log, got: %s", buf.String())
	}
}

func TestJSONFormatAndDynamicLevelSwitching(t *testing.T) {
	var buf bytes.Buffer
	mgr, err := NewManager(Config{
		Level:       "info",
		Format:      "json",
		DisableFile: true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	logger := mgr.Module("http")
	logger.Debug("hidden debug")
	if buf.Len() != 0 {
		t.Fatalf("expected debug log to be suppressed at info level")
	}

	lvl, err := mgr.SetLevel("debug")
	if err != nil || lvl != "debug" {
		t.Fatalf("SetLevel(debug) failed: lvl=%q err=%v", lvl, err)
	}
	logger.Debug("visible debug", "status", 200)

	var entry Entry
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &entry); err != nil {
		t.Fatalf("unmarshal json log line: %v (raw=%s)", err, buf.String())
	}
	if entry.Level != "DEBUG" || entry.Module != "http" || entry.Message != "visible debug" {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestRingBufferQueryAndSSESubscription(t *testing.T) {
	var buf bytes.Buffer
	mgr, err := NewManager(Config{
		Level:       "debug",
		BufferCap:   5,
		DisableFile: true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	_, ch, unsub := mgr.Subscribe()
	defer unsub()

	mgr.Module("csrf").Warn("origin mismatch", "req_id", "r1", "reason", "origin_not_allowed")
	mgr.Module("http").Info("ok", "req_id", "r2")
	mgr.Module("api").Error("db fail", "req_id", "r1")
	mgr.Module("cron").Info("tick 1")
	mgr.Module("cron").Info("tick 2")
	mgr.Module("cron").Info("tick 3")

	// Ring cap is 5, so oldest entry was evicted.
	all := mgr.Query(QueryOptions{Limit: 10})
	if all.BufferSize != 5 || len(all.Entries) != 5 {
		t.Fatalf("expected 5 buffered entries, got size=%d len=%d", all.BufferSize, len(all.Entries))
	}
	if all.Entries[0].Seq <= all.Entries[1].Seq {
		t.Fatalf("expected newest-first ordering")
	}

	reqFiltered := mgr.Query(QueryOptions{ReqID: "r1"})
	if len(reqFiltered.Entries) != 1 || reqFiltered.Entries[0].Module != "api" {
		t.Fatalf("expected 1 remaining r1 entry (api), got %+v", reqFiltered.Entries)
	}

	warnFiltered := mgr.Query(QueryOptions{Level: "warn"})
	if len(warnFiltered.Entries) != 1 || warnFiltered.Entries[0].Level != "ERROR" {
		t.Fatalf("expected only ERROR entry at warn+ filter, got %+v", warnFiltered.Entries)
	}

	select {
	case got := <-ch:
		if got.Module != "csrf" {
			t.Fatalf("expected first subscriber entry from csrf, got %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for subscriber entry")
	}
}

func TestRotatingFileWriterRotationAndPathSafety(t *testing.T) {
	dir := t.TempDir()
	w, err := NewRotatingFileWriter(dir, "master.log", 1, 2, 14)
	if err != nil {
		t.Fatalf("NewRotatingFileWriter: %v", err)
	}
	// Force small threshold for test without writing 1MB.
	w.mu.Lock()
	w.maxBytes = 200
	w.mu.Unlock()

	chunk := strings.Repeat("a", 120) + "\n"
	for i := 0; i < 6; i++ {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
		time.Sleep(5 * time.Millisecond)
	}

	files := w.ListFiles()
	if len(files) < 2 {
		t.Fatalf("expected active file + rotated gzip backups, got %+v", files)
	}
	if !files[0].Current || files[0].Name != "master.log" {
		t.Fatalf("expected active master.log first, got %+v", files[0])
	}
	if _, ok := w.ResolveFilePath("../secret.db"); ok {
		t.Fatalf("expected path traversal filename to be rejected")
	}
	resolved, ok := w.ResolveFilePath("master.log")
	if !ok || filepath.Dir(resolved) != dir {
		t.Fatalf("expected master.log to resolve inside %s, got %q (ok=%v)", dir, resolved, ok)
	}
	// Create a non-log file in dir and verify ResolveFilePath refuses it.
	_ = os.WriteFile(filepath.Join(dir, "other.txt"), []byte("x"), 0o600)
	if _, ok := w.ResolveFilePath("other.txt"); ok {
		t.Fatalf("expected untracked file other.txt to be rejected")
	}

	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestStdBridgeWriterTagAndLevelParsing(t *testing.T) {
	var buf bytes.Buffer
	mgr, err := NewManager(Config{
		Level:       "debug",
		DisableFile: true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	stdLog := mgr.StdLogger()
	stdLog.Printf("[cron] subscriptions refresh warn: timeout")
	stdLog.Printf("[master] init failed: boom")
	stdLog.Printf("[master] listening on :18080")

	res := mgr.Query(QueryOptions{Limit: 10})
	if len(res.Entries) != 3 {
		t.Fatalf("expected 3 bridged entries, got %d", len(res.Entries))
	}
	if res.Entries[0].Level != "INFO" || res.Entries[0].Module != "master" {
		t.Fatalf("unexpected entry[0]: %+v", res.Entries[0])
	}
	if res.Entries[1].Level != "ERROR" || res.Entries[1].Module != "master" {
		t.Fatalf("unexpected entry[1]: %+v", res.Entries[1])
	}
	if res.Entries[2].Level != "WARN" || res.Entries[2].Module != "cron" {
		t.Fatalf("unexpected entry[2]: %+v", res.Entries[2])
	}
}

func TestCircularRingBufferClearAndDisableRingBuffer(t *testing.T) {
	var buf bytes.Buffer
	mgr, err := NewManager(Config{
		Level:       "info",
		BufferCap:   3,
		DisableFile: true,
		Output:      &buf,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	for i := 1; i <= 7; i++ {
		mgr.Module("test").Info("msg", "idx", i)
	}
	res := mgr.Query(QueryOptions{Limit: 10})
	if res.BufferSize != 3 || len(res.Entries) != 3 {
		t.Fatalf("expected 3 entries after wrap-around, got size=%d len=%d", res.BufferSize, len(res.Entries))
	}
	if res.Entries[0].Seq != 7 || res.Entries[1].Seq != 6 || res.Entries[2].Seq != 5 {
		t.Fatalf("unexpected newest-first wrap order: %+v", res.Entries)
	}
	txt := string(mgr.FormatBufferText())
	if !strings.Contains(txt, "idx=5") || !strings.Contains(txt, "idx=7") || strings.Contains(txt, "idx=4") {
		t.Fatalf("unexpected chronological FormatBufferText:\n%s", txt)
	}

	mgr.ClearBuffer()
	afterClear := mgr.Query(QueryOptions{Limit: 10})
	if afterClear.BufferSize != 0 || len(afterClear.Entries) != 0 {
		t.Fatalf("expected empty buffer after ClearBuffer, got %+v", afterClear)
	}

	// DisableRingBuffer keeps console output active while skipping ring retention.
	var noRingBuf bytes.Buffer
	noRingMgr, err := NewManager(Config{
		Level:             "info",
		DisableRingBuffer: true,
		DisableFile:       true,
		Output:            &noRingBuf,
	})
	if err != nil {
		t.Fatalf("NewManager DisableRingBuffer: %v", err)
	}
	defer noRingMgr.Close()
	noRingMgr.Module("worker").Info("hello worker")
	if !strings.Contains(noRingBuf.String(), "hello worker") {
		t.Fatalf("expected console output when DisableRingBuffer=true, got %q", noRingBuf.String())
	}
	if q := noRingMgr.Query(QueryOptions{Limit: 10}); q.BufferSize != 0 || q.BufferCap != 0 || len(q.Entries) != 0 {
		t.Fatalf("expected empty ring when DisableRingBuffer=true, got %+v", q)
	}
}
