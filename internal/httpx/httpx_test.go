package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReadAndWriteJSONHelpers(t *testing.T) {
	// Empty body returns empty map.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("   "))
	m, err := ReadJSONWithLimit(rec, req, 128)
	if err != nil || len(m) != 0 {
		t.Fatalf("expected empty map for blank body, got %v err=%v", m, err)
	}

	// Null JSON body returns non-nil empty map.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader("null"))
	m, err = ReadJSONWithLimit(rec, req, 128)
	if err != nil || m == nil || len(m) != 0 {
		t.Fatalf("expected non-nil empty map for null body, got %v err=%v", m, err)
	}

	// Oversized payload triggers ErrBodyTooLarge and 413 response.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"k":"0123456789"}`))
	_, err = ReadJSONWithLimit(rec, req, 8)
	if !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("expected ErrBodyTooLarge, got %v", err)
	}
	WriteBodyReadFail(rec, err, "")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", rec.Code)
	}

	// ReadJSONAnyWithLimit preserves array JSON and sized error message.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`[1,2]`))
	anyVal, err := ReadJSONAnyWithLimit(rec, req, 64)
	if err != nil {
		t.Fatalf("ReadJSONAnyWithLimit array failed: %v", err)
	}
	if arr, ok := anyVal.([]any); !ok || len(arr) != 2 {
		t.Fatalf("expected []any len 2, got %#v", anyVal)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`[1,2,3,4,5,6]`))
	_, err = ReadJSONAnyWithLimit(rec, req, 5)
	if !errors.Is(err, ErrBodyTooLarge) || !strings.Contains(err.Error(), "max 5 bytes") {
		t.Fatalf("expected sized ErrBodyTooLarge, got %v", err)
	}

	// Standard error defaults empty code to INTERNAL_ERROR.
	rec = httptest.NewRecorder()
	WriteStandardError(rec, http.StatusBadRequest, "bad input", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode WriteStandardError: %v", err)
	}
	if payload["code"] != "INTERNAL_ERROR" || payload["error"] != "bad input" || payload["success"] != false {
		t.Fatalf("unexpected WriteStandardError payload: %+v", payload)
	}
	if _, hasMsg := payload["message"]; hasMsg {
		t.Fatalf("unexpected duplicate message key in WriteStandardError: %+v", payload)
	}
	if _, hasDetails := payload["details"]; hasDetails {
		t.Fatalf("unexpected nil details key in WriteStandardError: %+v", payload)
	}

	// WriteFailMessage emits canonical success=false and error.
	rec = httptest.NewRecorder()
	WriteFailMessage(rec, http.StatusConflict, "conflict")
	var failPayload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &failPayload); err != nil {
		t.Fatalf("decode WriteFailMessage: %v", err)
	}
	if failPayload["success"] != false || failPayload["error"] != "conflict" {
		t.Fatalf("unexpected WriteFailMessage payload: %+v", failPayload)
	}
	if _, hasMsg := failPayload["message"]; hasMsg {
		t.Fatalf("unexpected duplicate message key in WriteFailMessage: %+v", failPayload)
	}

	if got := MaskSecret("abcdefghij", 4, 4, "****"); got != "abcd****ghij" {
		t.Fatalf("MaskSecret len=10 expected abcd****ghij, got %q", got)
	}
	if got := MaskSecret("abcdefghi", 4, 4, "****"); got != "****" {
		t.Fatalf("MaskSecret len=9 expected ****, got %q", got)
	}
	if got := MaskSecret("", 4, 4, "****"); got != "" {
		t.Fatalf("MaskSecret empty expected empty, got %q", got)
	}
}

func TestMapAndPrimitiveHelpers(t *testing.T) {
	ts := NowISO()
	if _, err := time.Parse("2006-01-02T15:04:05.000Z", ts); err != nil {
		t.Fatalf("NowISO format invalid (%q): %v", ts, err)
	}
	u1, u2 := RandomUUID(), RandomUUID()
	if len(u1) != 36 || u1 == u2 {
		t.Fatalf("unexpected RandomUUID outputs: %q vs %q", u1, u2)
	}

	m := map[string]any{
		"raw":    "  hello  ",
		"num":    123,
		"bTrue":  "YES",
		"bFalse": "off",
		"bBad":   "maybe",
	}
	if got := StrVal(m, "raw"); got != "  hello  " {
		t.Fatalf("StrVal must preserve whitespace, got %q", got)
	}
	if got := TrimmedStr(m, "raw"); got != "hello" {
		t.Fatalf("TrimmedStr expected 'hello', got %q", got)
	}
	if got := StrVal(m, "num"); got != "" {
		t.Fatalf("StrVal non-string expected empty, got %q", got)
	}
	if !ToBoolFlag(m["bTrue"]) || ToBoolFlag(m["bFalse"]) || ToBoolFlag(m["bBad"]) {
		t.Fatalf("ToBoolFlag mismatch")
	}
	if !ParseBoolOrDefault(m, "bBad", true) || ParseBoolOrDefault(m, "bFalse", true) {
		t.Fatalf("ParseBoolOrDefault mismatch")
	}

	cp := CloneMap(m)
	cp["raw"] = "changed"
	if m["raw"] != "  hello  " {
		t.Fatalf("CloneMap mutated original map")
	}

	if got := ToStringSlice([]any{" a ", "", 42, "b"}); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("ToStringSlice unexpected: %v", got)
	}
	if got := DedupStringSlice([]string{" a ", "a", "", "b"}, true); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("DedupStringSlice unexpected: %v", got)
	}
}
