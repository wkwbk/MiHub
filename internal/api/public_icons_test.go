package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
)

var validTestPNG = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

func doAdminBinaryUpload(t *testing.T, baseURL, contentType string, body []byte) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/public/icons", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest POST /api/public/icons: %v", err)
	}
	req.Header.Set("Authorization", "Bearer test-desktop-token")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /api/public/icons: %v", err)
	}
	defer resp.Body.Close()
	out := make(map[string]any)
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestPublicIcons_UploadServeValidateAndBackupRoundTrip(t *testing.T) {
	inst := startTestMaster(t)
	base := inst.BaseURL()

	// 1. Unauthenticated upload must fail with 401.
	unauthReq, _ := http.NewRequest(http.MethodPost, base+"/api/public/icons", bytes.NewReader(validTestPNG))
	unauthReq.Header.Set("Content-Type", "image/png")
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatalf("unauthenticated POST /api/public/icons: %v", err)
	}
	unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated upload, got %d", unauthResp.StatusCode)
	}

	// 2. Reject invalid payloads: >200KB, non-image text, and unsafe SVG scripts/handlers.
	oversize := bytes.Repeat([]byte("A"), 205*1024)
	if code, _ := doAdminBinaryUpload(t, base, "image/png", oversize); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >200KB icon, got %d", code)
	}
	if code, _ := doAdminBinaryUpload(t, base, "image/png", []byte("not an image at all")); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-image payload, got %d", code)
	}
	unsafeSVGScript := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if code, _ := doAdminBinaryUpload(t, base, "image/svg+xml", unsafeSVGScript); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SVG containing <script>, got %d", code)
	}
	unsafeSVGOnload := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><rect width="10" height="10"/></svg>`)
	if code, _ := doAdminBinaryUpload(t, base, "image/svg+xml", unsafeSVGOnload); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for SVG containing onload=, got %d", code)
	}

	// 3. Upload valid PNG & SVG and verify deduplication.
	code, pngRes := doAdminBinaryUpload(t, base, "image/png", validTestPNG)
	if code != http.StatusOK || pngRes["success"] != true {
		t.Fatalf("PNG upload failed: %d %+v", code, pngRes)
	}
	pngData := pngRes["data"].(map[string]any)
	pngHash := pngData["hash"].(string)
	pngURL := pngData["url"].(string)
	if pngURL != "/api/public/icons/"+pngHash || pngData["mime"] != "image/png" {
		t.Fatalf("unexpected PNG upload metadata: %+v", pngData)
	}

	code, pngDupRes := doAdminBinaryUpload(t, base, "image/png", validTestPNG)
	if code != http.StatusOK || pngDupRes["data"].(map[string]any)["hash"] != pngHash {
		t.Fatalf("expected identical hash on duplicate PNG upload, got %d %+v", code, pngDupRes)
	}

	validSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M2 2h20v20H2z"/></svg>`)
	code, svgRes := doAdminBinaryUpload(t, base, "image/svg+xml", validSVG)
	if code != http.StatusOK || svgRes["success"] != true {
		t.Fatalf("SVG upload failed: %d %+v", code, svgRes)
	}
	svgURL := svgRes["data"].(map[string]any)["url"].(string)

	// 4. GET /api/public/icons/<hash> serves exact bytes, immutable cache, sandbox CSP, ETag 304, and no Set-Cookie.
	jar, _ := cookiejar.New(nil)
	cookieClient := &http.Client{Jar: jar}
	loginResp, _ := postJSONWithClient(t, cookieClient, base, "/api/login", map[string]string{"password": "test-admin-password"})
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/login failed: %d", loginResp.StatusCode)
	}

	getResp, err := cookieClient.Get(base + svgURL)
	if err != nil {
		t.Fatalf("GET %s: %v", svgURL, err)
	}
	gotSVG, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK || !bytes.Equal(gotSVG, validSVG) {
		t.Fatalf("GET %s unexpected response: status=%d len=%d", svgURL, getResp.StatusCode, len(gotSVG))
	}
	if ct := getResp.Header.Get("Content-Type"); ct != "image/svg+xml" {
		t.Fatalf("Content-Type = %q, want image/svg+xml", ct)
	}
	if cc := getResp.Header.Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q, want immutable", cc)
	}
	if csp := getResp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("expected sandbox CSP header, got %q", csp)
	}
	if xcto := getResp.Header.Get("X-Content-Type-Options"); xcto != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", xcto)
	}
	if len(getResp.Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("did not expect Set-Cookie on immutable public icon response, got %v", getResp.Header.Values("Set-Cookie"))
	}

	etag := getResp.Header.Get("ETag")
	condReq, _ := http.NewRequest(http.MethodGet, base+svgURL, nil)
	condReq.Header.Set("If-None-Match", etag)
	condResp, err := http.DefaultClient.Do(condReq)
	if err != nil {
		t.Fatalf("conditional GET %s: %v", svgURL, err)
	}
	condBody, _ := io.ReadAll(condResp.Body)
	condResp.Body.Close()
	if condResp.StatusCode != http.StatusNotModified || len(condBody) != 0 {
		t.Fatalf("expected 304 empty body, got %d (%d bytes)", condResp.StatusCode, len(condBody))
	}

	// 5. Positive allowlist validation on collection items: reject data:, javascript:, blob:, //host, /.., oversized text;
	// accept hosted /api/public/icons/<hash>, https:// URL, and short emoji.
	invalidIcons := []string{
		"data:image/png;base64,iVBORw0KGgo=",
		"javascript:alert(1)",
		"blob:https://example.com/123",
		"//evil.com/icon.png",
		"/../secret.png",
		strings.Repeat("x", 32),
	}
	for _, badIcon := range invalidIcons {
		code, iconErr := doAdminJSON(t, base, http.MethodPost, "/api/clients", map[string]any{
			"name": "BadIconClient",
			"icon": badIcon,
		})
		if code != http.StatusBadRequest {
			t.Fatalf("expected 400 when saving invalid icon %q, got %d %+v", badIcon, code, iconErr)
		}
	}

	for _, okIcon := range []string{"https://example.com/logo.png", "🚀"} {
		code, okRes := doAdminJSON(t, base, http.MethodPost, "/api/clients", map[string]any{
			"id":        "ok-icon-client",
			"name":      "OkIconClient",
			"icon":      okIcon,
			"platforms": []string{"windows"},
			"url":       "https://example.com/client",
		})
		if code != http.StatusOK || okRes["success"] != true {
			t.Fatalf("expected 200 saving valid icon %q, got %d %+v", okIcon, code, okRes)
		}
	}

	code, saveClientRes := doAdminJSON(t, base, http.MethodPost, "/api/clients", map[string]any{
		"id":        "hosted-icon-client",
		"name":      "HostedIconClient",
		"icon":      pngURL,
		"platforms": []string{"windows"},
		"url":       "https://example.com/client",
	})
	if code != http.StatusOK || saveClientRes["success"] != true {
		t.Fatalf("expected 200 saving client with hosted icon URL, got %d %+v", code, saveClientRes)
	}

	// Replace hosted-icon-client's icon from pngURL to a freshly uploaded svgURL -> pngURL is immediately GC'd (404), svgURL stays 200.
	code, swapSvgRes := doAdminBinaryUpload(t, base, "image/svg+xml", validSVG)
	if code != http.StatusOK || swapSvgRes["success"] != true {
		t.Fatalf("fresh SVG upload before swap failed: %d %+v", code, swapSvgRes)
	}
	svgURL = swapSvgRes["data"].(map[string]any)["url"].(string)

	code, swapRes := doAdminJSON(t, base, http.MethodPost, "/api/clients", map[string]any{
		"id":        "hosted-icon-client",
		"name":      "HostedIconClient",
		"icon":      svgURL,
		"platforms": []string{"windows"},
		"url":       "https://example.com/client",
	})
	if code != http.StatusOK || swapRes["success"] != true {
		t.Fatalf("expected 200 swapping icon to svgURL, got %d %+v", code, swapRes)
	}
	gcResp, err := http.Get(base + pngURL)
	if err != nil {
		t.Fatalf("GET GC'd pngURL: %v", err)
	}
	gcResp.Body.Close()
	if gcResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected unreferenced icon %s to be deleted immediately (404), got %d", pngURL, gcResp.StatusCode)
	}
	activeSvgResp, err := http.Get(base + svgURL)
	if err != nil {
		t.Fatalf("GET active svgURL: %v", err)
	}
	activeSvgResp.Body.Close()
	if activeSvgResp.StatusCode != http.StatusOK {
		t.Fatalf("expected active icon %s to stay 200, got %d", svgURL, activeSvgResp.StatusCode)
	}

	// 6. Backup export & restore into a fresh master preserves publicIcons and serves the active icon URL.
	code, exportRes := doAdminJSON(t, base, http.MethodPost, "/api/backup/export", map[string]any{
		"scope": "full",
	})
	if code != http.StatusOK || exportRes["success"] != true {
		t.Fatalf("backup export failed: %d %+v", code, exportRes)
	}

	inst2 := startTestMaster(t)
	base2 := inst2.BaseURL()
	code, restoreRes := doAdminJSON(t, base2, http.MethodPost, "/api/backup/restore", map[string]any{
		"payload": exportRes["exportData"],
		"scope":   "full",
	})
	if code != http.StatusOK || restoreRes["success"] != true {
		t.Fatalf("backup restore failed: %d %+v", code, restoreRes)
	}

	restoredResp, err := http.Get(base2 + svgURL)
	if err != nil {
		t.Fatalf("GET restored icon %s: %v", svgURL, err)
	}
	restoredBytes, _ := io.ReadAll(restoredResp.Body)
	restoredResp.Body.Close()
	if restoredResp.StatusCode != http.StatusOK || !bytes.Equal(restoredBytes, validSVG) {
		t.Fatalf("expected restored icon 200 with exact SVG bytes, got status=%d len=%d", restoredResp.StatusCode, len(restoredBytes))
	}
}
