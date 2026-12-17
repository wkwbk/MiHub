package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/wkwbk/MiHub/internal/db"
)

const (
	DefaultMaxAnalyticsEvents     = 50000
	MinMaxAnalyticsEvents         = 1000
	MaxMaxAnalyticsEvents         = 500000
	DefaultAnalyticsRetentionDays = 30
)

// AnalyticsEvent represents a normalized subscription or portal access event stored in `sub_access_events`.
type AnalyticsEvent struct {
	ID           string  `json:"id"`
	TsMs         int64   `json:"tsMs"`
	ProfileID    string  `json:"profileId"`
	ProfileName  string  `json:"profileName"`
	ShareID      string  `json:"shareId,omitempty"`
	ShareRemark  string  `json:"shareRemark,omitempty"`
	AccessType   string  `json:"accessType"`
	Outcome      string  `json:"outcome"`
	RejectReason string  `json:"rejectReason,omitempty"`
	HTTPStatus   int     `json:"httpStatus"`
	VisitorHash  string  `json:"visitorHash"`
	ClientIP     string  `json:"clientIp"`
	CountryCode  string  `json:"countryCode"`
	Country      string  `json:"country"`
	Region       string  `json:"region,omitempty"`
	City         string  `json:"city,omitempty"`
	Lat          float64 `json:"lat,omitempty"`
	Lon          float64 `json:"lon,omitempty"`
	Timezone     string  `json:"timezone,omitempty"`
	ISP          string  `json:"isp,omitempty"`
	ASN          string  `json:"asn,omitempty"`
	ClientKind   string  `json:"clientKind"`
	ClientName   string  `json:"clientName"`
	Browser      string  `json:"browser,omitempty"`
	BrowserType  string  `json:"browserType,omitempty"`
	OS           string  `json:"os"`
	Device       string  `json:"device"`
	DeviceType   string  `json:"deviceType"`
	RefererHost  string  `json:"refererHost,omitempty"`
	Language     string  `json:"language,omitempty"`
	TargetFormat string  `json:"targetFormat,omitempty"`
	UserAgent    string  `json:"userAgent,omitempty"`
	Domain       string  `json:"domain,omitempty"`
	DurationMs   int64   `json:"durationMs"`
	NodeCount    int     `json:"nodeCount"`
	SourceCount  int     `json:"sourceCount,omitempty"`
	SuccessCount int     `json:"successCount,omitempty"`
	FailCount    int     `json:"failCount,omitempty"`
}

// AnalyticsQuery configures filtering and time window for analytics queries.
type AnalyticsQuery struct {
	ProfileID  string
	ShareID    string
	Outcome    string
	ClientKind string
	Range      string // "1h" | "24h" | "7d" | "30d"
	NowMs      int64
}

// AnalyticsOverview summarizes key KPIs for the selected filter/window.
type AnalyticsOverview struct {
	TotalVisits      int64   `json:"totalVisits"`
	UniqueVisitors   int64   `json:"uniqueVisitors"`
	RealtimeVisits5m int64   `json:"realtimeVisits5m"`
	RealtimeVisits1h int64   `json:"realtimeVisits1h"`
	AllowedVisits    int64   `json:"allowedVisits"`
	BlockedVisits    int64   `json:"blockedVisits"`
	ErrorVisits      int64   `json:"errorVisits"`
	BlockRate        float64 `json:"blockRate"`
	AvgDurationMs    int64   `json:"avgDurationMs"`
	TopCountryCode   string  `json:"topCountryCode"`
	TopCountry       string  `json:"topCountry"`
	TopCountryVisits int64   `json:"topCountryVisits"`
}

// AnalyticsTimeseriesPoint represents one time bucket in the traffic trend chart.
type AnalyticsTimeseriesPoint struct {
	TsMs           int64 `json:"tsMs"`
	TotalVisits    int64 `json:"totalVisits"`
	AllowedVisits  int64 `json:"allowedVisits"`
	BlockedVisits  int64 `json:"blockedVisits"`
	UniqueVisitors int64 `json:"uniqueVisitors"`
}

// AnalyticsDimItem represents one ranked entry in a dimensional breakdown.
type AnalyticsDimItem struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Extra    string `json:"extra,omitempty"`
	Count    int64  `json:"count"`
	Visitors int64  `json:"visitors"`
}

// AnalyticsBreakdowns holds ranked Top-N breakdowns across all requested dimensions.
type AnalyticsBreakdowns struct {
	Countries     []AnalyticsDimItem `json:"countries"`
	Cities        []AnalyticsDimItem `json:"cities"`
	Clients       []AnalyticsDimItem `json:"clients"`
	Browsers      []AnalyticsDimItem `json:"browsers"`
	BrowserTypes  []AnalyticsDimItem `json:"browserTypes"`
	OSes          []AnalyticsDimItem `json:"oses"`
	Devices       []AnalyticsDimItem `json:"devices"`
	DeviceTypes   []AnalyticsDimItem `json:"deviceTypes"`
	Referers      []AnalyticsDimItem `json:"referers"`
	Languages     []AnalyticsDimItem `json:"languages"`
	Timezones     []AnalyticsDimItem `json:"timezones"`
	RejectReasons []AnalyticsDimItem `json:"rejectReasons"`
	Profiles      []AnalyticsDimItem `json:"profiles"`
}

// AnalyticsSummary combines overview KPIs, timeseries, and breakdowns.
type AnalyticsSummary struct {
	Range      string                     `json:"range"`
	FromMs     int64                      `json:"fromMs"`
	ToMs       int64                      `json:"toMs"`
	Overview   AnalyticsOverview          `json:"overview"`
	Timeseries []AnalyticsTimeseriesPoint `json:"timeseries"`
	Breakdowns AnalyticsBreakdowns        `json:"breakdowns"`
}

// GeoCountryPoint represents aggregated visits for one country ISO2 code.
type GeoCountryPoint struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Visits   int64  `json:"visits"`
	Visitors int64  `json:"visitors"`
	Blocked  int64  `json:"blocked"`
}

// GeoCityPoint represents aggregated visits for one city with coordinates.
type GeoCityPoint struct {
	City        string  `json:"city"`
	CountryCode string  `json:"countryCode"`
	Country     string  `json:"country"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	Visits      int64   `json:"visits"`
	Visitors    int64   `json:"visitors"`
}

// AnalyticsGeoResult holds country and city coordinate aggregations for world map rendering.
type AnalyticsGeoResult struct {
	Countries []GeoCountryPoint `json:"countries"`
	Cities    []GeoCityPoint    `json:"cities"`
}

// AnalyticsEventsQueryOptions configures pagination and detail filters for QueryEvents.
type AnalyticsEventsQueryOptions struct {
	ProfileName  string
	ShareMode    string // "" | "main" | "shares"
	ShareRemark  string
	RejectReason string
	Search       string
	MinTsMs      int64
	Page         int
	PageSize     int
}

// AnalyticsEventsPage holds a paginated slice of analytics events.
type AnalyticsEventsPage struct {
	Items      []AnalyticsEvent `json:"items"`
	Total      int64            `json:"total"`
	Page       int              `json:"page"`
	PageSize   int              `json:"pageSize"`
	TotalPages int              `json:"totalPages"`
}

// AnalyticsRepo manages structured analytics events in `sub_access_events`.
type AnalyticsRepo struct {
	db *db.DB
}

func NewAnalyticsRepo(database *db.DB) *AnalyticsRepo {
	return &AnalyticsRepo{db: database}
}

// ResolveAnalyticsRetention computes retention row cap and max age from settings.
func ResolveAnalyticsRetention(settings map[string]any) (maxRows int, maxAge time.Duration) {
	maxRows = DefaultMaxAnalyticsEvents
	days := DefaultAnalyticsRetentionDays
	if settings != nil {
		if n, ok := ToInt64(settings["analyticsMaxEntries"]); ok {
			switch {
			case n < MinMaxAnalyticsEvents:
				maxRows = MinMaxAnalyticsEvents
			case n > MaxMaxAnalyticsEvents:
				maxRows = MaxMaxAnalyticsEvents
			default:
				maxRows = int(n)
			}
		}
		if d, ok := ToInt64(settings["accessLogRetentionDays"]); ok {
			switch {
			case d < MinAccessLogRetentionDays:
				days = MinAccessLogRetentionDays
			case d > MaxAccessLogRetentionDays:
				days = MaxAccessLogRetentionDays
			default:
				days = int(d)
			}
		}
	}
	return maxRows, time.Duration(days) * 24 * time.Hour
}

const analyticsEventSelectCols = `
	id, ts_ms, profile_id, profile_name, share_id, share_remark,
	access_type, outcome, reject_reason, http_status, visitor_hash, client_ip,
	country_code, country, region, city, lat, lon, timezone, isp, asn,
	client_kind, client_name, browser, browser_type, os, device, device_type,
	referer_host, language, target_format, user_agent, domain, duration_ms, node_count,
	source_count, success_count, fail_count
`

func scanAnalyticsEvent(scanner interface{ Scan(...any) error }) (AnalyticsEvent, error) {
	var ev AnalyticsEvent
	err := scanner.Scan(
		&ev.ID, &ev.TsMs, &ev.ProfileID, &ev.ProfileName, &ev.ShareID, &ev.ShareRemark,
		&ev.AccessType, &ev.Outcome, &ev.RejectReason, &ev.HTTPStatus, &ev.VisitorHash, &ev.ClientIP,
		&ev.CountryCode, &ev.Country, &ev.Region, &ev.City, &ev.Lat, &ev.Lon, &ev.Timezone, &ev.ISP, &ev.ASN,
		&ev.ClientKind, &ev.ClientName, &ev.Browser, &ev.BrowserType, &ev.OS, &ev.Device, &ev.DeviceType,
		&ev.RefererHost, &ev.Language, &ev.TargetFormat, &ev.UserAgent, &ev.Domain, &ev.DurationMs, &ev.NodeCount,
		&ev.SourceCount, &ev.SuccessCount, &ev.FailCount,
	)
	return ev, err
}

func insertAnalyticsEventsInTx(txCtx context.Context, tx *sql.Tx, events []AnalyticsEvent) error {
	if len(events) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(txCtx, `
		INSERT OR REPLACE INTO sub_access_events (
			id, ts_ms, profile_id, profile_name, share_id, share_remark,
			access_type, outcome, reject_reason, http_status, visitor_hash, client_ip,
			country_code, country, region, city, lat, lon, timezone, isp, asn,
			client_kind, client_name, browser, browser_type, os, device, device_type,
			referer_host, language, target_format, user_agent, domain, duration_ms, node_count,
			source_count, success_count, fail_count
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, ev := range events {
		if ev.ID == "" || ev.TsMs <= 0 {
			continue
		}
		if _, err := stmt.ExecContext(
			txCtx,
			ev.ID, ev.TsMs, ev.ProfileID, ev.ProfileName, ev.ShareID, ev.ShareRemark,
			ev.AccessType, ev.Outcome, ev.RejectReason, ev.HTTPStatus, ev.VisitorHash, ev.ClientIP,
			ev.CountryCode, ev.Country, ev.Region, ev.City, ev.Lat, ev.Lon, ev.Timezone, ev.ISP, ev.ASN,
			ev.ClientKind, ev.ClientName, ev.Browser, ev.BrowserType, ev.OS, ev.Device, ev.DeviceType,
			ev.RefererHost, ev.Language, ev.TargetFormat, ev.UserAgent, ev.Domain, ev.DurationMs, ev.NodeCount,
			ev.SourceCount, ev.SuccessCount, ev.FailCount,
		); err != nil {
			return err
		}
	}
	return nil
}

// InsertBatch writes a batch of analytics events in one SQLite transaction.
func (r *AnalyticsRepo) InsertBatch(ctx context.Context, events []AnalyticsEvent) error {
	if r == nil || r.db == nil || len(events) == 0 {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return insertAnalyticsEventsInTx(txCtx, tx, events)
	})
}

// ListAll exports all analytics events ordered from newest to oldest.
func (r *AnalyticsRepo) ListAll(ctx context.Context) ([]AnalyticsEvent, error) {
	if r == nil || r.db == nil {
		return []AnalyticsEvent{}, nil
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT `+analyticsEventSelectCols+` FROM sub_access_events ORDER BY ts_ms DESC, id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("analytics list all: %w", err)
	}
	defer rows.Close()

	out := make([]AnalyticsEvent, 0)
	for rows.Next() {
		ev, scanErr := scanAnalyticsEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ReplaceAllInTx clears and replaces all `sub_access_events` rows inside an existing restore transaction.
func (r *AnalyticsRepo) ReplaceAllInTx(ctx context.Context, tx *sql.Tx, events []AnalyticsEvent) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM sub_access_events`); err != nil {
		return err
	}
	return insertAnalyticsEventsInTx(ctx, tx, events)
}

// Prune trims `sub_access_events` by age and maximum row cap.
func (r *AnalyticsRepo) Prune(ctx context.Context, maxRows int, maxAge time.Duration) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	if maxRows <= 0 {
		maxRows = DefaultMaxAnalyticsEvents
	}
	if maxAge <= 0 {
		maxAge = time.Duration(DefaultAnalyticsRetentionDays) * 24 * time.Hour
	}
	cutoffMs := time.Now().Add(-maxAge).UnixMilli()
	var deleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res1, err := tx.ExecContext(txCtx, `DELETE FROM sub_access_events WHERE ts_ms < ?`, cutoffMs)
		if err != nil {
			return err
		}
		n1, _ := res1.RowsAffected()
		var cutoffTs int64
		var cutoffID string
		var n2 int64
		qErr := tx.QueryRowContext(
			txCtx,
			`SELECT ts_ms, id FROM sub_access_events ORDER BY ts_ms DESC, id DESC LIMIT 1 OFFSET ?`,
			maxRows-1,
		).Scan(&cutoffTs, &cutoffID)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			return qErr
		}
		if qErr == nil {
			res2, err := tx.ExecContext(
				txCtx,
				`DELETE FROM sub_access_events WHERE ts_ms < ? OR (ts_ms = ? AND id < ?)`,
				cutoffTs, cutoffTs, cutoffID,
			)
			if err != nil {
				return err
			}
			n2, _ = res2.RowsAffected()
		}
		deleted = n1 + n2
		return nil
	})
	return deleted, err
}

// Clear removes analytics events for profileID, or all events when profileID is empty.
func (r *AnalyticsRepo) Clear(ctx context.Context, profileID string) error {
	return r.ClearScoped(ctx, profileID, "")
}

// ClearScoped removes analytics events matching profileID, or profileName when profileID is empty, or all events when both are empty.
func (r *AnalyticsRepo) ClearScoped(ctx context.Context, profileID, profileName string) error {
	if r == nil || r.db == nil {
		return nil
	}
	pid := strings.TrimSpace(profileID)
	pname := strings.TrimSpace(profileName)
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		switch {
		case pid != "":
			_, err := tx.ExecContext(txCtx, `DELETE FROM sub_access_events WHERE profile_id = ?`, pid)
			return err
		case pname != "":
			_, err := tx.ExecContext(txCtx, `DELETE FROM sub_access_events WHERE profile_name = ?`, pname)
			return err
		default:
			_, err := tx.ExecContext(txCtx, `DELETE FROM sub_access_events`)
			return err
		}
	})
}

func resolveRangeSpec(rawRange string, nowMs int64, allowAll bool) (normRange string, fromMs int64, toMs int64, bucketMs int64) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	toMs = nowMs
	switch strings.ToLower(strings.TrimSpace(rawRange)) {
	case "all":
		if allowAll {
			normRange = "all"
			fromMs = 0
			bucketMs = int64(24 * time.Hour / time.Millisecond)
			return normRange, fromMs, toMs, bucketMs
		}
		normRange = "24h"
		fromMs = nowMs - int64(24*time.Hour/time.Millisecond)
		bucketMs = int64(time.Hour / time.Millisecond)
	case "1h":
		normRange = "1h"
		fromMs = nowMs - int64(time.Hour/time.Millisecond)
		bucketMs = int64(5 * time.Minute / time.Millisecond)
	case "7d":
		normRange = "7d"
		fromMs = nowMs - int64(7*24*time.Hour/time.Millisecond)
		bucketMs = int64(6 * time.Hour / time.Millisecond)
	case "30d":
		normRange = "30d"
		fromMs = nowMs - int64(30*24*time.Hour/time.Millisecond)
		bucketMs = int64(24 * time.Hour / time.Millisecond)
	default:
		normRange = "24h"
		fromMs = nowMs - int64(24*time.Hour/time.Millisecond)
		bucketMs = int64(time.Hour / time.Millisecond)
	}
	return normRange, fromMs, toMs, bucketMs
}

func escapeLikePattern(raw string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(strings.ToLower(strings.TrimSpace(raw)))
}

func buildAnalyticsWhere(q AnalyticsQuery, fromMs, toMs int64, includeOutcome bool) (string, []any) {
	clauses := []string{"ts_ms >= ?"}
	args := []any{fromMs}
	if toMs > 0 {
		clauses = append(clauses, "ts_ms <= ?")
		args = append(args, toMs)
	}
	if pid := strings.TrimSpace(q.ProfileID); pid != "" {
		clauses = append(clauses, "profile_id = ?")
		args = append(args, pid)
	}
	if sid := strings.TrimSpace(q.ShareID); sid != "" {
		clauses = append(clauses, "share_id = ?")
		args = append(args, sid)
	}
	if includeOutcome {
		switch strings.ToLower(strings.TrimSpace(q.Outcome)) {
		case "", "all":
		case "partial":
			clauses = append(clauses, "outcome = 'allowed' AND fail_count > 0")
		case "allowed", "blocked", "error":
			clauses = append(clauses, "outcome = ?")
			args = append(args, strings.ToLower(strings.TrimSpace(q.Outcome)))
		}
	}
	if ck := strings.ToLower(strings.TrimSpace(q.ClientKind)); ck != "" && ck != "all" {
		clauses = append(clauses, "client_kind = ?")
		args = append(args, ck)
	}
	return "WHERE " + strings.Join(clauses, " AND "), args
}

// QuerySummary aggregates overview KPIs, time-bucketed trends, and Top-N dimension breakdowns.
func (r *AnalyticsRepo) QuerySummary(ctx context.Context, q AnalyticsQuery) (*AnalyticsSummary, error) {
	normRange, fromMs, toMs, bucketMs := resolveRangeSpec(q.Range, q.NowMs, false)
	out := &AnalyticsSummary{
		Range:      normRange,
		FromMs:     fromMs,
		ToMs:       toMs,
		Timeseries: make([]AnalyticsTimeseriesPoint, 0),
		Breakdowns: AnalyticsBreakdowns{
			Countries:     make([]AnalyticsDimItem, 0),
			Cities:        make([]AnalyticsDimItem, 0),
			Clients:       make([]AnalyticsDimItem, 0),
			Browsers:      make([]AnalyticsDimItem, 0),
			BrowserTypes:  make([]AnalyticsDimItem, 0),
			OSes:          make([]AnalyticsDimItem, 0),
			Devices:       make([]AnalyticsDimItem, 0),
			DeviceTypes:   make([]AnalyticsDimItem, 0),
			Referers:      make([]AnalyticsDimItem, 0),
			Languages:     make([]AnalyticsDimItem, 0),
			Timezones:     make([]AnalyticsDimItem, 0),
			RejectReasons: make([]AnalyticsDimItem, 0),
			Profiles:      make([]AnalyticsDimItem, 0),
		},
	}
	if r == nil || r.db == nil {
		return out, nil
	}

	whereSQL, whereArgs := buildAnalyticsWhere(q, fromMs, toMs, true)

	// 1. Overview KPIs
	var avgDur sql.NullFloat64
	if err := r.db.Reader.QueryRowContext(ctx, fmt.Sprintf(`
		SELECT
			COUNT(*),
			COUNT(DISTINCT NULLIF(visitor_hash, '')),
			COALESCE(SUM(CASE WHEN outcome = 'allowed' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN outcome = 'blocked' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN outcome = 'error' THEN 1 ELSE 0 END), 0),
			AVG(CASE WHEN duration_ms > 0 THEN duration_ms END)
		FROM sub_access_events
		%s
	`, whereSQL), whereArgs...).Scan(
		&out.Overview.TotalVisits,
		&out.Overview.UniqueVisitors,
		&out.Overview.AllowedVisits,
		&out.Overview.BlockedVisits,
		&out.Overview.ErrorVisits,
		&avgDur,
	); err != nil {
		return nil, fmt.Errorf("analytics overview: %w", err)
	}
	if avgDur.Valid {
		out.Overview.AvgDurationMs = int64(avgDur.Float64)
	}
	if out.Overview.TotalVisits > 0 {
		out.Overview.BlockRate = float64(out.Overview.BlockedVisits) * 100 / float64(out.Overview.TotalVisits)
	}

	// Realtime 5m & 1h counters (independent of range, still scoped to profile/share/outcome/clientKind)
	oneHourMs := int64(time.Hour / time.Millisecond)
	fiveMinMs := int64(5 * time.Minute / time.Millisecond)
	rtWhere1h, rtArgs1h := buildAnalyticsWhere(q, toMs-oneHourMs, toMs, true)
	rtArgs := append([]any{toMs - fiveMinMs}, rtArgs1h...)
	_ = r.db.Reader.QueryRowContext(
		ctx,
		fmt.Sprintf(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN ts_ms >= ? THEN 1 ELSE 0 END), 0) FROM sub_access_events %s`, rtWhere1h),
		rtArgs...,
	).Scan(&out.Overview.RealtimeVisits1h, &out.Overview.RealtimeVisits5m)

	// 2. Timeseries buckets (zero-filled)
	startBucket := (fromMs / bucketMs) * bucketMs
	endBucket := (toMs / bucketMs) * bucketMs
	bucketMap := make(map[int64]AnalyticsTimeseriesPoint)
	tsQuery := fmt.Sprintf(`
		SELECT
			(ts_ms / ?) * ? AS bucket_ts,
			COUNT(*),
			COALESCE(SUM(CASE WHEN outcome = 'allowed' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN outcome = 'blocked' THEN 1 ELSE 0 END), 0),
			COUNT(DISTINCT NULLIF(visitor_hash, ''))
		FROM sub_access_events
		%s
		GROUP BY bucket_ts
		ORDER BY bucket_ts ASC
	`, whereSQL)
	tsArgs := append([]any{bucketMs, bucketMs}, whereArgs...)
	tsRows, err := r.db.Reader.QueryContext(ctx, tsQuery, tsArgs...)
	if err != nil {
		return nil, fmt.Errorf("analytics timeseries: %w", err)
	}
	for tsRows.Next() {
		var pt AnalyticsTimeseriesPoint
		if scanErr := tsRows.Scan(&pt.TsMs, &pt.TotalVisits, &pt.AllowedVisits, &pt.BlockedVisits, &pt.UniqueVisitors); scanErr != nil {
			tsRows.Close()
			return nil, scanErr
		}
		bucketMap[pt.TsMs] = pt
	}
	if err := tsRows.Err(); err != nil {
		tsRows.Close()
		return nil, err
	}
	tsRows.Close()

	for b := startBucket; b <= endBucket; b += bucketMs {
		if pt, ok := bucketMap[b]; ok {
			out.Timeseries = append(out.Timeseries, pt)
		} else {
			out.Timeseries = append(out.Timeseries, AnalyticsTimeseriesPoint{TsMs: b})
		}
	}

	// 3. Dimension breakdowns (bounded 4-worker pool over concurrent Reader pool)
	queryDim := func(qCtx context.Context, keyExpr, labelExpr, extraExpr, extraClause string, limit int) ([]AnalyticsDimItem, error) {
		wSQL := whereSQL
		if extraClause != "" {
			wSQL += " AND " + extraClause
		}
		sqlStr := fmt.Sprintf(`
			SELECT
				%s AS dim_key,
				%s AS dim_label,
				%s AS dim_extra,
				COUNT(*) AS cnt,
				COUNT(DISTINCT NULLIF(visitor_hash, '')) AS uv
			FROM sub_access_events
			%s
			GROUP BY dim_key, dim_label, dim_extra
			ORDER BY cnt DESC, dim_key ASC
			LIMIT ?
		`, keyExpr, labelExpr, extraExpr, wSQL)
		args := append(append([]any(nil), whereArgs...), limit)
		rows, qErr := r.db.Reader.QueryContext(qCtx, sqlStr, args...)
		if qErr != nil {
			return nil, qErr
		}
		defer rows.Close()
		items := make([]AnalyticsDimItem, 0)
		for rows.Next() {
			var it AnalyticsDimItem
			if sErr := rows.Scan(&it.Key, &it.Label, &it.Extra, &it.Count, &it.Visitors); sErr != nil {
				return nil, sErr
			}
			items = append(items, it)
		}
		return items, rows.Err()
	}

	type dimSpec struct {
		keyExpr     string
		labelExpr   string
		extraExpr   string
		extraClause string
		limit       int
		dest        *[]AnalyticsDimItem
	}
	dims := []dimSpec{
		{"COALESCE(NULLIF(country_code, ''), 'Unknown')", "COALESCE(NULLIF(country, ''), NULLIF(country_code, ''), 'Unknown')", "''", "", 50, &out.Breakdowns.Countries},
		{"COALESCE(NULLIF(city, ''), 'Unknown')", "COALESCE(NULLIF(city, ''), 'Unknown')", "country_code", "city != ''", 50, &out.Breakdowns.Cities},
		{"COALESCE(NULLIF(client_name, ''), 'Unknown')", "COALESCE(NULLIF(client_name, ''), 'Unknown')", "client_kind", "client_kind = 'proxy'", 50, &out.Breakdowns.Clients},
		{"COALESCE(NULLIF(browser, ''), 'None')", "COALESCE(NULLIF(browser, ''), 'None')", "browser_type", "browser != '' AND client_kind = 'browser'", 50, &out.Breakdowns.Browsers},
		{"COALESCE(NULLIF(browser_type, ''), 'Unknown')", "COALESCE(NULLIF(browser_type, ''), 'Unknown')", "''", "", 50, &out.Breakdowns.BrowserTypes},
		{"COALESCE(NULLIF(os, ''), 'Unknown')", "COALESCE(NULLIF(os, ''), 'Unknown')", "''", "", 50, &out.Breakdowns.OSes},
		{"COALESCE(NULLIF(device, ''), 'Unknown')", "COALESCE(NULLIF(device, ''), 'Unknown')", "device_type", "", 50, &out.Breakdowns.Devices},
		{"COALESCE(NULLIF(device_type, ''), 'Unknown')", "COALESCE(NULLIF(device_type, ''), 'Unknown')", "''", "", 50, &out.Breakdowns.DeviceTypes},
		{"COALESCE(NULLIF(referer_host, ''), 'Direct')", "COALESCE(NULLIF(referer_host, ''), 'Direct')", "''", "", 50, &out.Breakdowns.Referers},
		{"COALESCE(NULLIF(language, ''), 'Unknown')", "COALESCE(NULLIF(language, ''), 'Unknown')", "''", "", 50, &out.Breakdowns.Languages},
		{"COALESCE(NULLIF(timezone, ''), 'Unknown')", "COALESCE(NULLIF(timezone, ''), 'Unknown')", "''", "", 50, &out.Breakdowns.Timezones},
		{"COALESCE(NULLIF(reject_reason, ''), 'blocked')", "COALESCE(NULLIF(reject_reason, ''), 'blocked')", "''", "outcome = 'blocked'", 50, &out.Breakdowns.RejectReasons},
		{"COALESCE(NULLIF(profile_id, ''), '__global__')", "COALESCE(NULLIF(profile_name, ''), NULLIF(profile_id, ''), 'Global / Unknown')", "''", "", 50, &out.Breakdowns.Profiles},
	}

	dimCtx, dimCancel := context.WithCancel(ctx)
	defer dimCancel()
	jobs := make(chan dimSpec, len(dims))
	for _, d := range dims {
		jobs <- d
	}
	close(jobs)

	var (
		wg       sync.WaitGroup
		firstErr error
		errOnce  sync.Once
	)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range jobs {
				if dimCtx.Err() != nil {
					return
				}
				items, dErr := queryDim(dimCtx, d.keyExpr, d.labelExpr, d.extraExpr, d.extraClause, d.limit)
				if dErr != nil {
					errOnce.Do(func() {
						firstErr = dErr
						dimCancel()
					})
					return
				}
				*d.dest = items
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	for _, c := range out.Breakdowns.Countries {
		if c.Key != "" && c.Key != "Unknown" {
			out.Overview.TopCountryCode = c.Key
			out.Overview.TopCountry = c.Label
			out.Overview.TopCountryVisits = c.Count
			break
		}
	}

	return out, nil
}

// QueryGeo aggregates country-level and city-coordinate visit counts for world map rendering.
func (r *AnalyticsRepo) QueryGeo(ctx context.Context, q AnalyticsQuery) (*AnalyticsGeoResult, error) {
	_, fromMs, toMs, _ := resolveRangeSpec(q.Range, q.NowMs, false)
	res := &AnalyticsGeoResult{
		Countries: make([]GeoCountryPoint, 0),
		Cities:    make([]GeoCityPoint, 0),
	}
	if r == nil || r.db == nil {
		return res, nil
	}

	whereSQL, whereArgs := buildAnalyticsWhere(q, fromMs, toMs, true)

	cRows, err := r.db.Reader.QueryContext(ctx, fmt.Sprintf(`
		SELECT
			UPPER(country_code) AS cc,
			COALESCE(MAX(NULLIF(country, '')), UPPER(country_code)) AS cname,
			COUNT(*) AS cnt,
			COUNT(DISTINCT NULLIF(visitor_hash, '')) AS uv,
			COALESCE(SUM(CASE WHEN outcome = 'blocked' THEN 1 ELSE 0 END), 0) AS blk
		FROM sub_access_events
		%s AND country_code != ''
		GROUP BY UPPER(country_code)
		ORDER BY cnt DESC
	`, whereSQL), whereArgs...)
	if err != nil {
		return nil, fmt.Errorf("analytics geo countries: %w", err)
	}
	for cRows.Next() {
		var pt GeoCountryPoint
		if scanErr := cRows.Scan(&pt.Code, &pt.Name, &pt.Visits, &pt.Visitors, &pt.Blocked); scanErr != nil {
			cRows.Close()
			return nil, scanErr
		}
		res.Countries = append(res.Countries, pt)
	}
	if err := cRows.Err(); err != nil {
		cRows.Close()
		return nil, err
	}
	cRows.Close()

	cityRows, err := r.db.Reader.QueryContext(ctx, fmt.Sprintf(`
		SELECT
			city,
			UPPER(country_code) AS cc,
			COALESCE(MAX(NULLIF(country, '')), UPPER(country_code)) AS cname,
			AVG(lat) AS avg_lat,
			AVG(lon) AS avg_lon,
			COUNT(*) AS cnt,
			COUNT(DISTINCT NULLIF(visitor_hash, '')) AS uv
		FROM sub_access_events
		%s AND city != '' AND (lat != 0 OR lon != 0)
		GROUP BY city, UPPER(country_code)
		ORDER BY cnt DESC
		LIMIT 100
	`, whereSQL), whereArgs...)
	if err != nil {
		return nil, fmt.Errorf("analytics geo cities: %w", err)
	}
	for cityRows.Next() {
		var pt GeoCityPoint
		if scanErr := cityRows.Scan(&pt.City, &pt.CountryCode, &pt.Country, &pt.Lat, &pt.Lon, &pt.Visits, &pt.Visitors); scanErr != nil {
			cityRows.Close()
			return nil, scanErr
		}
		res.Cities = append(res.Cities, pt)
	}
	if err := cityRows.Err(); err != nil {
		cityRows.Close()
		return nil, err
	}
	cityRows.Close()

	return res, nil
}

// QueryRecent returns the latest analytics events matching query filters.
func (r *AnalyticsRepo) QueryRecent(ctx context.Context, q AnalyticsQuery, limit int) ([]AnalyticsEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	page, err := r.QueryEvents(ctx, q, AnalyticsEventsQueryOptions{
		Page:     1,
		PageSize: limit,
	})
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// QueryEvents returns paginated analytics events with search, share, and reject-reason filtering.
func (r *AnalyticsRepo) QueryEvents(ctx context.Context, q AnalyticsQuery, opts AnalyticsEventsQueryOptions) (*AnalyticsEventsPage, error) {
	page := opts.Page
	if page < 1 {
		page = 1
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 1000 {
		pageSize = 1000
	}
	out := &AnalyticsEventsPage{
		Items:      make([]AnalyticsEvent, 0),
		Total:      0,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: 1,
	}
	if r == nil || r.db == nil {
		return out, nil
	}

	_, fromMs, toMs, _ := resolveRangeSpec(q.Range, q.NowMs, true)
	if opts.MinTsMs > fromMs {
		fromMs = opts.MinTsMs
	}
	whereSQL, whereArgs := buildAnalyticsWhere(q, fromMs, toMs, true)

	extraClauses := make([]string, 0, 5)
	if strings.TrimSpace(q.ProfileID) == "" {
		if pname := strings.TrimSpace(opts.ProfileName); pname != "" {
			extraClauses = append(extraClauses, "profile_name = ?")
			whereArgs = append(whereArgs, pname)
		}
	}
	switch strings.ToLower(strings.TrimSpace(opts.ShareMode)) {
	case "main":
		extraClauses = append(extraClauses, "share_id = ''")
	case "shares":
		extraClauses = append(extraClauses, "share_id != ''")
	}
	if sr := escapeLikePattern(opts.ShareRemark); sr != "" {
		extraClauses = append(extraClauses, `LOWER(share_remark) LIKE ? ESCAPE '\'`)
		whereArgs = append(whereArgs, "%"+sr+"%")
	}
	if rr := strings.TrimSpace(opts.RejectReason); rr != "" {
		extraClauses = append(extraClauses, "outcome = 'blocked' AND COALESCE(NULLIF(reject_reason, ''), 'blocked') = ?")
		whereArgs = append(whereArgs, rr)
	}
	if sq := escapeLikePattern(opts.Search); sq != "" {
		pattern := "%" + sq + "%"
		searchCols := []string{
			"profile_name",
			"profile_id",
			"share_remark",
			"share_id",
			"client_ip",
			"user_agent",
			"client_name",
			"target_format",
			"domain",
			"reject_reason",
			"city",
			"country",
		}
		parts := make([]string, 0, len(searchCols))
		for _, col := range searchCols {
			parts = append(parts, fmt.Sprintf(`LOWER(%s) LIKE ? ESCAPE '\'`, col))
			whereArgs = append(whereArgs, pattern)
		}
		extraClauses = append(extraClauses, "("+strings.Join(parts, " OR ")+")")
	}
	if len(extraClauses) > 0 {
		whereSQL += " AND " + strings.Join(extraClauses, " AND ")
	}

	var total int64
	if err := r.db.Reader.QueryRowContext(
		ctx,
		fmt.Sprintf(`SELECT COUNT(*) FROM sub_access_events %s`, whereSQL),
		whereArgs...,
	).Scan(&total); err != nil {
		return nil, fmt.Errorf("analytics events count: %w", err)
	}
	out.Total = total
	if total > 0 {
		out.TotalPages = int((total + int64(pageSize) - 1) / int64(pageSize))
	}

	offset := (page - 1) * pageSize
	args := append(append([]any(nil), whereArgs...), pageSize, offset)
	rows, err := r.db.Reader.QueryContext(ctx, fmt.Sprintf(`
		SELECT `+analyticsEventSelectCols+`
		FROM sub_access_events
		%s
		ORDER BY ts_ms DESC, id DESC
		LIMIT ? OFFSET ?
	`, whereSQL), args...)
	if err != nil {
		return nil, fmt.Errorf("analytics events: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		ev, scanErr := scanAnalyticsEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out.Items = append(out.Items, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
