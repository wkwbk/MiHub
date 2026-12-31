package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/netutil"
	"github.com/wkwbk/MiHub/internal/repo"
)

func TestSigV4DeterministicVectorAndQueryEncoding(t *testing.T) {
	// Verify deterministic AWS SigV4 output against AWS reference ListBucket vector:
	// GET https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J
	req, err := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	fixedTime := time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC)
	signS3Request(req, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1", "s3", nil, fixedTime)

	if got := req.Header.Get("x-amz-date"); got != "20130524T000000Z" {
		t.Fatalf("x-amz-date = %q, want 20130524T000000Z", got)
	}
	if got := req.Header.Get("x-amz-content-sha256"); got != emptySHA256Hex {
		t.Fatalf("x-amz-content-sha256 = %q", got)
	}
	wantAuth := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"
	if got := req.Header.Get("Authorization"); got != wantAuth {
		t.Fatalf("Authorization =\n  %q\nwant:\n  %q", got, wantAuth)
	}

	// Verify query string encoding & buildR2ObjectURL emit %20 instead of + and sort lexicographically.
	qReq, _ := http.NewRequest(http.MethodGet, "https://acct.r2.cloudflarestorage.com/bkt?prefix=MiHub%2Ftest+dir&list-type=2", nil)
	qs := canonicalQueryString(qReq.URL.Query())
	wantQS := "list-type=2&prefix=MiHub%2Ftest%20dir"
	if qs != wantQS {
		t.Fatalf("canonicalQueryString = %q, want %q", qs, wantQS)
	}
	builtURL, err := buildR2ObjectURL("https://acct.r2.cloudflarestorage.com", "bkt", "", url.Values{
		"list-type": {"2"},
		"prefix":    {"MiHub/test dir/"},
	})
	if err != nil {
		t.Fatalf("buildR2ObjectURL: %v", err)
	}
	if !strings.Contains(builtURL, "prefix=MiHub%2Ftest%20dir%2F") || strings.Contains(builtURL, "+") {
		t.Fatalf("unexpected buildR2ObjectURL query encoding: %q", builtURL)
	}
}

func TestS3XMLParsingAndErrorFormatting(t *testing.T) {
	xmlData := `<?xml version="1.0" encoding="UTF-8"?>
<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
  <Name>my-bucket</Name>
  <IsTruncated>true</IsTruncated>
  <NextContinuationToken>tok-2</NextContinuationToken>
  <Contents>
    <Key>MiHub/mihub-backup-2026-12-03-10-00-00.json</Key>
    <LastModified>2026-12-03T02:00:00.000Z</LastModified>
    <Size>1234</Size>
  </Contents>
</ListBucketResult>`

	res, err := parseS3ListBucketResult([]byte(xmlData))
	if err != nil {
		t.Fatalf("parseS3ListBucketResult: %v", err)
	}
	if !res.IsTruncated || res.NextContinuationToken != "tok-2" || len(res.Contents) != 1 {
		t.Fatalf("unexpected parsed result: %+v", res)
	}
	if res.Contents[0].Size != 1234 || res.Contents[0].Key != "MiHub/mihub-backup-2026-12-03-10-00-00.json" {
		t.Fatalf("unexpected object entry: %+v", res.Contents[0])
	}

	errXML := `<Error><Code>NoSuchBucket</Code><Message>The specified bucket does not exist.</Message></Error>`
	errMsg := formatS3Error("R2 连接测试", http.StatusNotFound, []byte(errXML)).Error()
	if !strings.Contains(errMsg, "NoSuchBucket") || !strings.Contains(errMsg, "Bucket 不存在") {
		t.Fatalf("unexpected formatted S3 error: %q", errMsg)
	}
}

func TestR2ConfigValidationAndSecurity(t *testing.T) {
	cases := []struct {
		name         string
		cfg          R2Config
		allowPrivate bool
		wantErr      string
	}{
		{
			name: "missing accountId and endpoint",
			cfg: R2Config{
				Bucket:          "valid-bucket",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
			},
			wantErr: "Account ID",
		},
		{
			name: "http rejected in production mode",
			cfg: R2Config{
				Endpoint:        "http://example.r2.cloudflarestorage.com",
				Bucket:          "valid-bucket",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
			},
			wantErr: "https://",
		},
		{
			name: "private IP rejected in production mode",
			cfg: R2Config{
				Endpoint:        "https://127.0.0.1:9000",
				Bucket:          "valid-bucket",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
			},
			wantErr: "R2 Endpoint 不合法",
		},
		{
			name: "invalid bucket name",
			cfg: R2Config{
				AccountID:       "0123456789abcdef0123456789abcdef",
				Bucket:          "Bad_Bucket!",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
			},
			wantErr: "Bucket",
		},
		{
			name: "prefix path traversal rejected",
			cfg: R2Config{
				AccountID:       "0123456789abcdef0123456789abcdef",
				Bucket:          "valid-bucket",
				Prefix:          "MiHub/../secret",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
			},
			wantErr: "..",
		},
		{
			name: "filename template path char rejected",
			cfg: R2Config{
				AccountID:        "0123456789abcdef0123456789abcdef",
				Bucket:           "valid-bucket",
				FilenameTemplate: "../bad.json",
				AccessKeyID:      "ak",
				SecretAccessKey:  "sk",
			},
			wantErr: "非法路径字符",
		},
		{
			name: "accountId derives default endpoint",
			cfg: R2Config{
				AccountID:       "abcdef1234567890",
				Bucket:          "valid-bucket",
				Prefix:          "/MiHub/prod/",
				AccessKeyID:     "ak",
				SecretAccessKey: "sk",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tc.cfg
			err := assertSafeR2Config(&cfg, tc.allowPrivate)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if cfg.Endpoint != "https://abcdef1234567890.r2.cloudflarestorage.com" {
				t.Fatalf("derived endpoint = %q", cfg.Endpoint)
			}
			if cfg.Prefix != "MiHub/prod" {
				t.Fatalf("normalized prefix = %q", cfg.Prefix)
			}
			if cfg.Region != "auto" {
				t.Fatalf("default region = %q", cfg.Region)
			}
		})
	}
}

func setupInternalBackupService(t *testing.T) (*Service, *repo.SettingsRepo, *repo.DataRepo) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(context.Background(), filepath.Join(dir, "mihub.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	settings := repo.NewSettingsRepo(database)
	cache := repo.NewCacheRepo(database)
	data := repo.NewDataRepo(database)
	gb := repo.NewGuestbookRepo(database)
	svc := NewService(Deps{
		DB:        database,
		Settings:  settings,
		Cache:     cache,
		Data:      data,
		Guestbook: gb,
	})
	svc.SetOutboundPolicy(netutil.OutboundPolicy{AllowPrivate: true})
	return svc, settings, data
}

func TestR2LifecycleMockServerAndSecretIsolation(t *testing.T) {
	ctx := context.Background()
	svc, settings, data := setupInternalBackupService(t)

	type storedObj struct {
		body         []byte
		lastModified string
	}
	var mu sync.Mutex
	objects := make(map[string]storedObj)

	mockR2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") ||
			r.Header.Get("x-amz-date") == "" ||
			r.Header.Get("x-amz-content-sha256") == "" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `<Error><Code>AccessDenied</Code><Message>Missing SigV4 headers</Message></Error>`)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/mihub-bkt") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<Error><Code>NoSuchBucket</Code><Message>Not found</Message></Error>`)
			return
		}

		objKey := strings.TrimPrefix(r.URL.Path, "/mihub-bkt")
		objKey = strings.TrimPrefix(objKey, "/")

		mu.Lock()
		defer mu.Unlock()

		switch r.Method {
		case http.MethodGet:
			if objKey == "" && r.URL.Query().Get("list-type") == "2" {
				prefix := r.URL.Query().Get("prefix")
				var keys []string
				for k := range objects {
					if prefix == "" || strings.HasPrefix(k, prefix) {
						keys = append(keys, k)
					}
				}
				slices.Sort(keys)
				res := s3ListBucketResult{}
				for _, k := range keys {
					res.Contents = append(res.Contents, s3ListObject{
						Key:          k,
						LastModified: objects[k].lastModified,
						Size:         int64(len(objects[k].body)),
					})
				}
				w.Header().Set("Content-Type", "application/xml")
				_ = xml.NewEncoder(w).Encode(res)
				return
			}
			obj, ok := objects[objKey]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>Not found</Message></Error>`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(obj.body)

		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			objects[objKey] = storedObj{
				body:         raw,
				lastModified: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodDelete:
			delete(objects, objKey)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer mockR2.Close()

	// Seed pre-existing old backups to test pagination/retention pruning (keep 2).
	objects["MiHub/mihub-backup-2026-01-01-00-00-01.json"] = storedObj{
		body:         []byte(`{"version":2}`),
		lastModified: "2026-01-01T00:00:01.000Z",
	}
	objects["MiHub/mihub-backup-2026-01-02-00-00-01.json"] = storedObj{
		body:         []byte(`{"version":2}`),
		lastModified: "2026-01-02T00:00:01.000Z",
	}

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "R2Main",
		"r2Backup": map[string]any{
			"enabled":          true,
			"endpoint":         mockR2.URL,
			"region":           "auto",
			"bucket":           "mihub-bkt",
			"accessKeyId":      "r2-ak-test",
			"secretAccessKey":  "r2-sk-secret",
			"prefix":           "MiHub",
			"filenameTemplate": "mihub-backup-{datetime}.json",
			"backupScope":      "dataAndSettings",
			"retentionCount":   2,
		},
	}); err != nil {
		t.Fatalf("PutJSON settings: %v", err)
	}
	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-r2-1",
		"name":    "R2Sub",
		"url":     "https://example.com/r2sub",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}

	// 1. Test connection
	if err := svc.TestR2(ctx, nil); err != nil {
		t.Fatalf("TestR2: %v", err)
	}

	// 2. Run backup (should upload new file and prune oldest so total == 2)
	runRes, err := svc.RunR2Backup(ctx, "manual", "")
	if err != nil {
		t.Fatalf("RunR2Backup: %v", err)
	}
	uploadedKey := fmt.Sprint(runRes["file"])
	if !strings.HasPrefix(uploadedKey, "MiHub/mihub-backup-") {
		t.Fatalf("unexpected uploadedKey: %q", uploadedKey)
	}

	// Verify exported payload includes full unfiltered settings (including r2Backup).
	mu.Lock()
	rawUploaded := objects[uploadedKey].body
	keyCount := len(objects)
	_, oldestStillExists := objects["MiHub/mihub-backup-2026-01-01-00-00-01.json"]
	mu.Unlock()
	if keyCount != 2 || oldestStillExists {
		t.Fatalf("expected retentionCount=2 to prune oldest; count=%d oldestExists=%v", keyCount, oldestStillExists)
	}
	var exported BackupPayload
	if err := json.Unmarshal(rawUploaded, &exported); err != nil {
		t.Fatalf("unmarshal uploaded backup: %v", err)
	}
	if r2Map, ok := exported.Data.Settings["r2Backup"].(map[string]any); !ok || r2Map["secretAccessKey"] != "r2-sk-secret" {
		t.Fatalf("expected r2Backup exported unfiltered in full v3 backup, got %#v", exported.Data.Settings["r2Backup"])
	}

	// 3. List backups
	files, err := svc.ListR2Backups(ctx)
	if err != nil {
		t.Fatalf("ListR2Backups: %v", err)
	}
	if len(files) != 2 || files[0].Path != uploadedKey {
		t.Fatalf("unexpected list result: %+v", files)
	}

	// 4. Reject out-of-prefix download/delete
	if _, err := svc.DownloadR2Backup(ctx, "other/secret.json"); err == nil {
		t.Fatalf("expected error for out-of-prefix download")
	}
	if err := svc.DeleteR2Backup(ctx, "../escape.json"); err == nil {
		t.Fatalf("expected error for traversal delete")
	}

	// 5. Modify data, download R2 backup, restore dataAndSettings, verify R2 secret preserved!
	_ = data.PutSubscription(ctx, map[string]any{
		"id":      "sub-extra",
		"name":    "ExtraSub",
		"url":     "https://example.com/extra",
		"enabled": true,
	})
	rawPayload, err := svc.DownloadR2Backup(ctx, uploadedKey)
	if err != nil {
		t.Fatalf("DownloadR2Backup: %v", err)
	}
	if _, err := svc.Restore(ctx, rawPayload, RestoreOptions{Scope: "dataAndSettings"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	subsAfter, _ := data.ListResources(ctx)
	if len(subsAfter) != 1 || subsAfter[0]["id"] != "sub-r2-1" {
		t.Fatalf("expected restored subscriptions == [sub-r2-1], got %+v", subsAfter)
	}
	settingsAfter, _, _ := settings.GetMap(ctx, repo.SettingsKeyMain)
	r2After, _ := settingsAfter["r2Backup"].(map[string]any)
	if r2After == nil || r2After["secretAccessKey"] != "r2-sk-secret" {
		t.Fatalf("expected r2Backup secretAccessKey preserved on restore, got %+v", r2After)
	}

	// 6. Delete remaining backup
	if err := svc.DeleteR2Backup(ctx, uploadedKey); err != nil {
		t.Fatalf("DeleteR2Backup: %v", err)
	}
	filesAfterDel, err := svc.ListR2Backups(ctx)
	if err != nil {
		t.Fatalf("ListR2Backups after delete: %v", err)
	}
	if len(filesAfterDel) != 1 {
		t.Fatalf("expected 1 file left after delete, got %d", len(filesAfterDel))
	}
}

func TestR2SecretsAndSQLiteSnapshotLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, settings, data := setupInternalBackupService(t)

	type storedObj struct {
		body         []byte
		lastModified string
	}
	var mu sync.Mutex
	objects := make(map[string]storedObj)

	mockR2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/mihub-bkt"), "/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			if key == "" && r.URL.Query().Get("list-type") == "2" {
				var keys []string
				for k := range objects {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				res := s3ListBucketResult{}
				for _, k := range keys {
					res.Contents = append(res.Contents, s3ListObject{
						Key:          k,
						LastModified: objects[k].lastModified,
						Size:         int64(len(objects[k].body)),
					})
				}
				w.Header().Set("Content-Type", "application/xml")
				_ = xml.NewEncoder(w).Encode(res)
				return
			}
			obj, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(obj.body)
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			objects[key] = storedObj{
				body:         raw,
				lastModified: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
			}
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer mockR2.Close()

	// Seed 1 old JSON and 1 old SQLite snapshot to verify independent per-kind retention (retentionCount=1).
	objects["MiHub/mihub-backup-2026-01-01-00-00-00.json"] = storedObj{
		body:         []byte(`{"version":2}`),
		lastModified: "2026-01-01T00:00:00.000Z",
	}
	objects["MiHub/mihub-backup-2026-01-01-00-00-00.db.gz"] = storedObj{
		body:         []byte("old-sqlite"),
		lastModified: "2026-01-01T00:00:00.000Z",
	}

	if err := settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName": "R2Full",
		"shortLink": map[string]any{
			"enabled":  true,
			"provider": "sink",
			"apiUrl":   "https://short.example.com",
			"apiToken": "sl-secret-123",
		},
		"cronSecret": "cron-secret-xyz",
		"r2Backup": map[string]any{
			"enabled":             true,
			"endpoint":            mockR2.URL,
			"region":              "auto",
			"bucket":              "mihub-bkt",
			"accessKeyId":         "r2-ak",
			"secretAccessKey":     "r2-sk-keep",
			"prefix":              "MiHub",
			"filenameTemplate":    "mihub-backup-{datetime}.json",
			"backupScope":         "dataOnly",
			"includeSqliteBackup": false,
			"retentionCount":      1,
		},
	}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}
	if err := data.PutSubscription(ctx, map[string]any{
		"id":      "sub-1",
		"name":    "SubOne",
		"url":     "https://example.com/sub1",
		"enabled": true,
	}); err != nil {
		t.Fatalf("PutSubscription: %v", err)
	}

	// Run with live overrides (simulating unsaved UI toggles).
	incSQLite := true
	runRes, err := svc.RunR2BackupWithOptions(ctx, "manual", RemoteRunOptions{
		Scope:               "dataAndSettings",
		IncludeSQLiteBackup: &incSQLite,
	})
	if err != nil {
		t.Fatalf("RunR2BackupWithOptions: %v", err)
	}
	jsonKey := fmt.Sprint(runRes["file"])
	sqliteKey := fmt.Sprint(runRes["sqliteFile"])
	if !strings.HasSuffix(jsonKey, ".json") || !strings.HasSuffix(sqliteKey, ".db.gz") {
		t.Fatalf("unexpected keys json=%q sqlite=%q", jsonKey, sqliteKey)
	}

	// Independent retentionCount=1 should keep 1 json + 1 sqlite (total 2), pruning the 2026-01-01 ones.
	files, err := svc.ListR2Backups(ctx)
	if err != nil {
		t.Fatalf("ListR2Backups: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files (1 json + 1 sqlite), got %d: %+v", len(files), files)
	}
	kinds := map[string]bool{}
	for _, f := range files {
		kinds[f.Kind] = true
	}
	if !kinds["json"] || !kinds["sqlite"] {
		t.Fatalf("expected both json and sqlite kinds in list, got %+v", files)
	}

	// Download raw .db.gz and verify valid gzip + SQLite header.
	rawDB, fname, ctype, err := svc.DownloadR2Raw(ctx, sqliteKey)
	if err != nil {
		t.Fatalf("DownloadR2Raw: %v", err)
	}
	if !strings.HasSuffix(fname, ".db.gz") || ctype != "application/gzip" {
		t.Fatalf("unexpected raw download metadata fname=%q ctype=%q", fname, ctype)
	}
	gz, err := gzip.NewReader(bytes.NewReader(rawDB))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	sqliteBytes, err := io.ReadAll(gz)
	_ = gz.Close()
	if err != nil {
		t.Fatalf("read gzipped sqlite: %v", err)
	}
	if !strings.HasPrefix(string(sqliteBytes), "SQLite format 3\x00") {
		t.Fatalf("expected valid SQLite header in downloaded snapshot")
	}

	// DownloadR2Backup (JSON restore path) must reject .db.gz explicitly.
	if _, err := svc.DownloadR2Backup(ctx, sqliteKey); err == nil {
		t.Fatalf("expected DownloadR2Backup to reject .db.gz")
	}

	// Mutate shortLink locally, then restore JSON from R2 and verify shortLink syncs while r2Backup secret stays intact.
	_ = settings.PutJSON(ctx, repo.SettingsKeyMain, map[string]any{
		"fileName":  "Mutated",
		"shortLink": map[string]any{"enabled": false, "apiUrl": "", "apiToken": ""},
		"r2Backup": map[string]any{
			"enabled":         true,
			"endpoint":        mockR2.URL,
			"region":          "auto",
			"bucket":          "mihub-bkt",
			"accessKeyId":     "r2-ak",
			"secretAccessKey": "r2-sk-keep",
			"prefix":          "MiHub",
		},
	})
	rawPayload, err := svc.DownloadR2Backup(ctx, jsonKey)
	if err != nil {
		t.Fatalf("DownloadR2Backup: %v", err)
	}
	if _, err := svc.Restore(ctx, rawPayload, RestoreOptions{Scope: "dataAndSettings"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	after, _, _ := settings.GetMap(ctx, repo.SettingsKeyMain)
	slAfter, _ := after["shortLink"].(map[string]any)
	if slAfter == nil || slAfter["enabled"] != true || slAfter["apiUrl"] != "https://short.example.com" || slAfter["apiToken"] != "sl-secret-123" {
		t.Fatalf("expected shortLink synced from R2 restore, got %#v", after["shortLink"])
	}
	r2After, _ := after["r2Backup"].(map[string]any)
	if r2After == nil || r2After["secretAccessKey"] != "r2-sk-keep" {
		t.Fatalf("expected r2Backup secret preserved, got %#v", r2After)
	}

	// Standalone SQLite backup + delete .db.gz.
	sqRes, err := svc.RunR2SQLiteBackup(ctx, "manual")
	if err != nil {
		t.Fatalf("RunR2SQLiteBackup: %v", err)
	}
	sqKey2 := fmt.Sprint(sqRes["file"])
	if sqRes["kind"] != "sqlite" || !strings.HasSuffix(sqKey2, ".db.gz") {
		t.Fatalf("unexpected RunR2SQLiteBackup result: %+v", sqRes)
	}
	if err := svc.DeleteR2Backup(ctx, sqKey2); err != nil {
		t.Fatalf("DeleteR2Backup(.db.gz): %v", err)
	}
}
