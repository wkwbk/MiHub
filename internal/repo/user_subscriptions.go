package repo

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// UserSubscription represents the 1:1 subscription delivery configuration and runtime usage for a user.
type UserSubscription struct {
	UserID            string   `json:"userId"`
	PlanID            string   `json:"planId"`
	Token             string   `json:"token"`
	DisplayName       string   `json:"displayName"`
	Description       string   `json:"description"`
	Tags              []string `json:"tags"`
	BurnAfterRead     bool     `json:"burnAfterRead"`
	MaxUses           int64    `json:"maxUses"`
	UsedCount         int64    `json:"usedCount"`
	GraceSeconds      int64    `json:"graceSeconds"`
	ExpireMode        string   `json:"expireMode"`
	ExpireDurationSec int64    `json:"expireDurationSec"`
	ExpiresAt         *int64   `json:"expiresAt"`
	FirstUsedAt       *int64   `json:"firstUsedAt"`
	Passcode          string   `json:"passcode"`
	LockedTarget      string   `json:"lockedTarget"`
	HideTrafficInfo   bool     `json:"hideTrafficInfo"`
	ClientPolicy      string   `json:"clientPolicy"`
	AllowedClients    []string `json:"allowedClients"`
	MaxUniqueIPs      int64    `json:"maxUniqueIps"`
	IPWindowHours     int64    `json:"ipWindowHours"`
	FailAction        string   `json:"failAction"`
	ShortLink         string   `json:"shortLink"`
	NotifyOnAccess    bool     `json:"notifyOnAccess"`
	FetchMinInterval  *int64   `json:"fetchMinInterval"`
	FetchLimitMode    string   `json:"fetchLimitMode"`
	PortalMode        string   `json:"portalMode"`
	PortalRedirectURL string   `json:"portalRedirectUrl"`
	PortalNotice      string   `json:"portalNotice"`
	LastUsedAt        *int64   `json:"lastUsedAt"`
	LastUsedIP        string   `json:"lastUsedIp"`
	LastUsedUA        string   `json:"lastUsedUa"`
	CreatedAt         int64    `json:"createdAt"`
	UpdatedAt         int64    `json:"updatedAt"`
	ActiveIPCount     int      `json:"activeIpCount"`
	Status            string   `json:"status"`
}

// ConsumeUserSubInput holds metadata for consuming a single subscription pull atomically.
type ConsumeUserSubInput struct {
	UserID    string
	ClientIP  string
	UserAgent string
	NowMs     int64
}

// ConsumeUserSubResult describes the atomic outcome of a user subscription pull.
type ConsumeUserSubResult struct {
	Allowed      bool
	Reason       string
	FirstUsedNow bool
	Subscription *UserSubscription
}

// UserSubIPRecord represents an active IP entry tracked for a user's subscription endpoint.
type UserSubIPRecord struct {
	UserID      string `json:"userId"`
	IPKey       string `json:"ipKey"`
	FirstSeenAt int64  `json:"firstSeenAt"`
	LastSeenAt  int64  `json:"lastSeenAt"`
	HitCount    int64  `json:"hitCount"`
}

// EffectiveMaxUses returns 1 when burn-after-reading is enabled, otherwise MaxUses.
func (s *UserSubscription) EffectiveMaxUses() int64 {
	if s == nil {
		return 0
	}
	if s.BurnAfterRead {
		return 1
	}
	if s.MaxUses < 0 {
		return 0
	}
	return s.MaxUses
}

// ComputeUserSubStatus evaluates the lifecycle status for a UserSubscription at nowMs.
func ComputeUserSubStatus(s *UserSubscription, userEnabled bool, nowMs int64) string {
	if s == nil || !userEnabled {
		return "disabled"
	}
	if s.ExpiresAt != nil && nowMs >= *s.ExpiresAt {
		return "expired"
	}
	if eff := s.EffectiveMaxUses(); eff > 0 && s.UsedCount >= eff {
		if s.BurnAfterRead {
			return "burned"
		}
		return "exhausted"
	}
	if s.ExpireMode == "after_first_use" && s.FirstUsedAt == nil {
		return "pending"
	}
	return "active"
}

// GenerateUserSubToken returns a random RFC 4122 lowercase UUID v4 subscription token.
func GenerateUserSubToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullableInt64Ptr(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func joinAllowedClients(clients []string) string {
	if len(clients) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(clients))
	out := make([]string, 0, len(clients))
	for _, c := range clients {
		norm := strings.ToLower(strings.TrimSpace(c))
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return strings.Join(out, ",")
}

func splitAllowedClients(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		norm := strings.ToLower(strings.TrimSpace(p))
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out
}

const userSubColumns = `
	user_id, COALESCE(plan_id, ''), token, display_name, description, tags_json,
	burn_after_read, max_uses, used_count, grace_seconds,
	expire_mode, expire_duration_sec, expires_at, first_used_at,
	passcode, locked_target, hide_traffic_info, client_policy, allowed_clients,
	max_unique_ips, ip_window_hours, fail_action, short_link,
	notify_on_access, fetch_min_interval, fetch_limit_mode,
	portal_mode, portal_redirect_url, portal_notice,
	last_used_at, last_used_ip, last_used_ua, created_at, updated_at
`

const userSubInsertColumns = `
	user_id, plan_id, token, display_name, description, tags_json,
	burn_after_read, max_uses, used_count, grace_seconds,
	expire_mode, expire_duration_sec, expires_at, first_used_at,
	passcode, locked_target, hide_traffic_info, client_policy, allowed_clients,
	max_unique_ips, ip_window_hours, fail_action, short_link,
	notify_on_access, fetch_min_interval, fetch_limit_mode,
	portal_mode, portal_redirect_url, portal_notice,
	last_used_at, last_used_ip, last_used_ua, created_at, updated_at
`

type userSubRowScanner interface {
	Scan(dest ...any) error
}

func scanUserSubscription(row userSubRowScanner, nowMs int64) (*UserSubscription, error) {
	var (
		s                 UserSubscription
		tagsJSON          string
		burnAfterRead     int
		hideTrafficInfo   int
		notifyOnAccess    int
		allowedClientsRaw string
		expiresAt         sql.NullInt64
		firstUsedAt       sql.NullInt64
		fetchMinInterval  sql.NullInt64
		lastUsedAt        sql.NullInt64
	)
	if err := row.Scan(
		&s.UserID,
		&s.PlanID,
		&s.Token,
		&s.DisplayName,
		&s.Description,
		&tagsJSON,
		&burnAfterRead,
		&s.MaxUses,
		&s.UsedCount,
		&s.GraceSeconds,
		&s.ExpireMode,
		&s.ExpireDurationSec,
		&expiresAt,
		&firstUsedAt,
		&s.Passcode,
		&s.LockedTarget,
		&hideTrafficInfo,
		&s.ClientPolicy,
		&allowedClientsRaw,
		&s.MaxUniqueIPs,
		&s.IPWindowHours,
		&s.FailAction,
		&s.ShortLink,
		&notifyOnAccess,
		&fetchMinInterval,
		&s.FetchLimitMode,
		&s.PortalMode,
		&s.PortalRedirectURL,
		&s.PortalNotice,
		&lastUsedAt,
		&s.LastUsedIP,
		&s.LastUsedUA,
		&s.CreatedAt,
		&s.UpdatedAt,
	); err != nil {
		return nil, err
	}
	s.BurnAfterRead = burnAfterRead != 0
	s.HideTrafficInfo = hideTrafficInfo != 0
	s.NotifyOnAccess = notifyOnAccess != 0
	s.AllowedClients = splitAllowedClients(allowedClientsRaw)
	if strings.TrimSpace(tagsJSON) != "" {
		var tags []string
		if err := json.Unmarshal([]byte(tagsJSON), &tags); err == nil {
			s.Tags = NormalizeTagArray(tags)
		}
	}
	if s.Tags == nil {
		s.Tags = []string{}
	}
	if expiresAt.Valid {
		v := expiresAt.Int64
		s.ExpiresAt = &v
	}
	if firstUsedAt.Valid {
		v := firstUsedAt.Int64
		s.FirstUsedAt = &v
	}
	if fetchMinInterval.Valid {
		v := fetchMinInterval.Int64
		s.FetchMinInterval = &v
	}
	if lastUsedAt.Valid {
		v := lastUsedAt.Int64
		s.LastUsedAt = &v
	}
	if s.ExpireMode == "" {
		s.ExpireMode = "never"
	}
	if s.ClientPolicy == "" {
		s.ClientPolicy = "inherit"
	}
	if s.FailAction == "" {
		s.FailAction = "notice_node"
	}
	if s.PortalMode == "" {
		s.PortalMode = "inherit"
	}
	if s.IPWindowHours <= 0 {
		s.IPWindowHours = 24
	}
	s.Status = ComputeUserSubStatus(&s, true, nowMs)
	return &s, nil
}

func normalizeUserSubForWrite(s *UserSubscription) {
	s.UserID = strings.TrimSpace(s.UserID)
	s.PlanID = strings.TrimSpace(s.PlanID)
	s.Token = strings.TrimSpace(s.Token)
	s.DisplayName = strings.TrimSpace(s.DisplayName)
	s.Description = strings.TrimSpace(s.Description)
	s.Tags = NormalizeTagArray(s.Tags)
	if s.MaxUses < 0 {
		s.MaxUses = 0
	}
	if s.GraceSeconds < 0 {
		s.GraceSeconds = 0
	}
	if s.ExpireMode == "" {
		s.ExpireMode = "never"
	}
	if s.ExpireDurationSec < 0 {
		s.ExpireDurationSec = 0
	}
	if s.ClientPolicy == "" {
		s.ClientPolicy = "inherit"
	}
	if s.MaxUniqueIPs < 0 {
		s.MaxUniqueIPs = 0
	}
	if s.IPWindowHours <= 0 {
		s.IPWindowHours = 24
	}
	if s.FailAction == "" {
		s.FailAction = "notice_node"
	}
	s.FetchLimitMode = strings.ToLower(strings.TrimSpace(s.FetchLimitMode))
	if s.FetchLimitMode != "cache" && s.FetchLimitMode != "strict" {
		s.FetchLimitMode = ""
	}
	if s.FetchMinInterval != nil {
		v := *s.FetchMinInterval
		if v < 0 {
			v = 0
		} else if v > 1440 {
			v = 1440
		}
		s.FetchMinInterval = &v
	}
	s.PortalMode = strings.ToLower(strings.TrimSpace(s.PortalMode))
	switch s.PortalMode {
	case "inherit", "portal", "redirect", "raw":
	default:
		s.PortalMode = "inherit"
	}
	s.PortalRedirectURL = strings.TrimSpace(s.PortalRedirectURL)
	s.PortalNotice = strings.TrimSpace(s.PortalNotice)
	s.LockedTarget = strings.ToLower(strings.TrimSpace(s.LockedTarget))
	s.ShortLink = strings.TrimSpace(s.ShortLink)
	s.AllowedClients = splitAllowedClients(joinAllowedClients(s.AllowedClients))
}

func upsertUserSubscriptionInTx(txCtx context.Context, tx *sql.Tx, s UserSubscription) error {
	tagsRaw, _ := json.Marshal(NormalizeTagArray(s.Tags))
	_, err := tx.ExecContext(
		txCtx,
		`INSERT INTO user_subscriptions (`+userSubInsertColumns+`)
		 VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(user_id) DO UPDATE SET
		     plan_id = excluded.plan_id,
		     token = excluded.token,
		     display_name = excluded.display_name,
		     description = excluded.description,
		     tags_json = excluded.tags_json,
		     burn_after_read = excluded.burn_after_read,
		     max_uses = excluded.max_uses,
		     grace_seconds = excluded.grace_seconds,
		     expire_mode = excluded.expire_mode,
		     expire_duration_sec = excluded.expire_duration_sec,
		     expires_at = excluded.expires_at,
		     first_used_at = excluded.first_used_at,
		     passcode = excluded.passcode,
		     locked_target = excluded.locked_target,
		     hide_traffic_info = excluded.hide_traffic_info,
		     client_policy = excluded.client_policy,
		     allowed_clients = excluded.allowed_clients,
		     max_unique_ips = excluded.max_unique_ips,
		     ip_window_hours = excluded.ip_window_hours,
		     fail_action = excluded.fail_action,
		     short_link = CASE WHEN excluded.short_link != '' THEN excluded.short_link ELSE user_subscriptions.short_link END,
		     notify_on_access = excluded.notify_on_access,
		     fetch_min_interval = excluded.fetch_min_interval,
		     fetch_limit_mode = excluded.fetch_limit_mode,
		     portal_mode = excluded.portal_mode,
		     portal_redirect_url = excluded.portal_redirect_url,
		     portal_notice = excluded.portal_notice,
		     updated_at = excluded.updated_at`,
		s.UserID,
		s.PlanID,
		s.Token,
		s.DisplayName,
		s.Description,
		string(tagsRaw),
		boolToInt(s.BurnAfterRead),
		s.MaxUses,
		s.UsedCount,
		s.GraceSeconds,
		s.ExpireMode,
		s.ExpireDurationSec,
		nullableInt64Ptr(s.ExpiresAt),
		nullableInt64Ptr(s.FirstUsedAt),
		s.Passcode,
		s.LockedTarget,
		boolToInt(s.HideTrafficInfo),
		s.ClientPolicy,
		joinAllowedClients(s.AllowedClients),
		s.MaxUniqueIPs,
		s.IPWindowHours,
		s.FailAction,
		s.ShortLink,
		boolToInt(s.NotifyOnAccess),
		nullableInt64Ptr(s.FetchMinInterval),
		s.FetchLimitMode,
		s.PortalMode,
		s.PortalRedirectURL,
		s.PortalNotice,
		nullableInt64Ptr(s.LastUsedAt),
		s.LastUsedIP,
		s.LastUsedUA,
		s.CreatedAt,
		s.UpdatedAt,
	)
	return err
}

func (r *DataRepo) encryptPasscode(passcode string) (string, error) {
	if r == nil || r.keyring == nil || passcode == "" {
		return passcode, nil
	}
	enc, _, err := r.keyring.EnsureEncrypted(passcode)
	return enc, err
}

func (r *DataRepo) decryptPasscode(passcode string) (string, error) {
	if r == nil || r.keyring == nil || passcode == "" {
		return passcode, nil
	}
	return r.keyring.DecryptString(passcode)
}

func (r *DataRepo) decryptUserSub(s *UserSubscription) (*UserSubscription, error) {
	if s == nil {
		return nil, nil
	}
	dec, err := r.decryptPasscode(s.Passcode)
	if err != nil {
		return nil, fmt.Errorf("decrypt user subscription %q passcode: %w", s.UserID, err)
	}
	s.Passcode = dec
	return s, nil
}

// MigratePlaintextPasscodes encrypts any legacy plaintext user_subscriptions.passcode rows in place.
func (r *DataRepo) MigratePlaintextPasscodes(ctx context.Context) error {
	if r == nil || r.keyring == nil {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(txCtx, `SELECT user_id, passcode FROM user_subscriptions WHERE passcode != ''`)
		if err != nil {
			return err
		}
		type item struct {
			userID   string
			passcode string
		}
		var updates []item
		for rows.Next() {
			var uid, pc string
			if scanErr := rows.Scan(&uid, &pc); scanErr != nil {
				rows.Close()
				return scanErr
			}
			if enc, changed, encErr := r.keyring.EnsureEncrypted(pc); encErr != nil {
				rows.Close()
				return encErr
			} else if changed {
				updates = append(updates, item{userID: uid, passcode: enc})
			}
		}
		if rErr := rows.Err(); rErr != nil {
			rows.Close()
			return rErr
		}
		rows.Close()
		for _, upd := range updates {
			if _, execErr := tx.ExecContext(txCtx, `UPDATE user_subscriptions SET passcode = ? WHERE user_id = ?`, upd.passcode, upd.userID); execErr != nil {
				return execErr
			}
		}
		return nil
	})
}

// UpsertUserSubscription persists or updates the 1:1 user_subscriptions row for sub.UserID.
func (r *DataRepo) UpsertUserSubscription(ctx context.Context, sub UserSubscription) (*UserSubscription, error) {
	nowMs := time.Now().UnixMilli()
	if strings.TrimSpace(sub.Token) == "" {
		sub.Token = GenerateUserSubToken()
	}
	if sub.CreatedAt <= 0 {
		sub.CreatedAt = nowMs
	}
	if sub.UpdatedAt <= 0 {
		sub.UpdatedAt = nowMs
	}
	normalizeUserSubForWrite(&sub)
	if sub.UserID == "" {
		return nil, fmt.Errorf("userId is required")
	}
	encPass, err := r.encryptPasscode(sub.Passcode)
	if err != nil {
		return nil, err
	}
	dbSub := sub
	dbSub.Passcode = encPass

	if err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return upsertUserSubscriptionInTx(txCtx, tx, dbSub)
	}); err != nil {
		return nil, err
	}
	saved, found, err := r.GetUserSubscriptionByUserID(ctx, sub.UserID)
	if err != nil {
		return nil, err
	}
	if !found {
		return &sub, nil
	}
	return saved, nil
}

// UpsertUserSubscriptionInTx persists sub inside an existing SQLite transaction.
func (r *DataRepo) UpsertUserSubscriptionInTx(txCtx context.Context, tx *sql.Tx, sub UserSubscription) (UserSubscription, error) {
	nowMs := time.Now().UnixMilli()
	if strings.TrimSpace(sub.Token) == "" {
		sub.Token = GenerateUserSubToken()
	}
	if sub.CreatedAt <= 0 {
		sub.CreatedAt = nowMs
	}
	if sub.UpdatedAt <= 0 {
		sub.UpdatedAt = nowMs
	}
	normalizeUserSubForWrite(&sub)
	if sub.UserID == "" {
		return UserSubscription{}, fmt.Errorf("userId is required")
	}
	encPass, err := r.encryptPasscode(sub.Passcode)
	if err != nil {
		return UserSubscription{}, err
	}
	dbSub := sub
	dbSub.Passcode = encPass
	if err := upsertUserSubscriptionInTx(txCtx, tx, dbSub); err != nil {
		return UserSubscription{}, err
	}
	sub.Status = ComputeUserSubStatus(&sub, true, nowMs)
	return sub, nil
}

// GetUserSubscriptionByUserID loads the 1:1 UserSubscription for userID.
func (r *DataRepo) GetUserSubscriptionByUserID(ctx context.Context, userID string) (*UserSubscription, bool, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, false, nil
	}
	row := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT `+userSubColumns+` FROM user_subscriptions WHERE user_id = ? LIMIT 1`,
		userID,
	)
	s, err := scanUserSubscription(row, time.Now().UnixMilli())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get user subscription %q: %w", userID, err)
	}
	if _, decErr := r.decryptUserSub(s); decErr != nil {
		return nil, true, decErr
	}
	r.overlayUserSubUsage(s)
	return s, true, nil
}

// GetUserSubscriptionByToken resolves a UserSubscription by token (case-insensitive).
func (r *DataRepo) GetUserSubscriptionByToken(ctx context.Context, token string) (*UserSubscription, bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, false, nil
	}
	row := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT `+userSubColumns+` FROM user_subscriptions WHERE token = ? COLLATE NOCASE LIMIT 1`,
		token,
	)
	s, err := scanUserSubscription(row, time.Now().UnixMilli())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get user subscription by token %q: %w", token, err)
	}
	if _, decErr := r.decryptUserSub(s); decErr != nil {
		return nil, true, decErr
	}
	r.overlayUserSubUsage(s)
	return s, true, nil
}

// UserSubTokenExists reports whether token is already claimed by user_subscriptions.
func (r *DataRepo) UserSubTokenExists(ctx context.Context, token, excludeUserID string) (bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return false, nil
	}
	var count int
	if err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM user_subscriptions WHERE token = ? COLLATE NOCASE AND user_id != ?`,
		token, strings.TrimSpace(excludeUserID),
	).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *DataRepo) populateUserSubActiveIPCounts(ctx context.Context, subs []UserSubscription, nowMs int64) error {
	if len(subs) == 0 {
		return nil
	}
	cutoffs := make(map[string]int64, len(subs))
	var firstCutoff int64
	uniformCutoff := true
	minCutoff := int64(0)
	for i := range subs {
		winHours := subs[i].IPWindowHours
		if winHours <= 0 {
			winHours = 24
		}
		cutoff := nowMs - winHours*3600*1000
		cutoffs[subs[i].UserID] = cutoff
		if i == 0 {
			firstCutoff = cutoff
			minCutoff = cutoff
		} else {
			if cutoff != firstCutoff {
				uniformCutoff = false
			}
			if cutoff < minCutoff {
				minCutoff = cutoff
			}
		}
	}

	countsByUserID := make(map[string]int, len(subs))
	const chunkSize = 200
	for start := 0; start < len(subs); start += chunkSize {
		end := start + chunkSize
		if end > len(subs) {
			end = len(subs)
		}
		chunk := subs[start:end]
		chunkIDs := make([]string, len(chunk))
		for i := range chunk {
			chunkIDs[i] = chunk[i].UserID
		}
		placeholders, args := sqlInClause(nil, chunkIDs)
		if uniformCutoff {
			args = append(args, firstCutoff)
			cntRows, err := r.db.Reader.QueryContext(
				ctx,
				fmt.Sprintf(`SELECT user_id, COUNT(*) FROM user_sub_ips WHERE user_id IN (%s) AND last_seen_at >= ? GROUP BY user_id`, placeholders),
				args...,
			)
			if err != nil {
				return err
			}
			for cntRows.Next() {
				var uid string
				var cnt int
				if scanErr := cntRows.Scan(&uid, &cnt); scanErr != nil {
					cntRows.Close()
					return scanErr
				}
				countsByUserID[uid] += cnt
			}
			if rowsErr := cntRows.Err(); rowsErr != nil {
				cntRows.Close()
				return rowsErr
			}
			cntRows.Close()
		} else {
			args = append(args, minCutoff)
			ipRows, err := r.db.Reader.QueryContext(
				ctx,
				fmt.Sprintf(`SELECT user_id, last_seen_at FROM user_sub_ips WHERE user_id IN (%s) AND last_seen_at >= ?`, placeholders),
				args...,
			)
			if err != nil {
				return err
			}
			for ipRows.Next() {
				var uid string
				var lastSeen int64
				if scanErr := ipRows.Scan(&uid, &lastSeen); scanErr != nil {
					ipRows.Close()
					return scanErr
				}
				if lastSeen >= cutoffs[uid] {
					countsByUserID[uid]++
				}
			}
			if rowsErr := ipRows.Err(); rowsErr != nil {
				ipRows.Close()
				return rowsErr
			}
			ipRows.Close()
		}
	}
	for i := range subs {
		subs[i].ActiveIPCount = countsByUserID[subs[i].UserID]
		r.overlayUserSubUsage(&subs[i])
	}
	return nil
}

// ListAllUserSubscriptions returns all user_subscriptions rows with decrypted passcodes, active IP counts, and usage overlays.
func (r *DataRepo) ListAllUserSubscriptions(ctx context.Context, nowMs int64) ([]UserSubscription, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT `+userSubColumns+` FROM user_subscriptions ORDER BY created_at ASC, user_id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	subs := make([]UserSubscription, 0)
	for rows.Next() {
		s, scanErr := scanUserSubscription(rows, nowMs)
		if scanErr != nil {
			return nil, scanErr
		}
		if _, decErr := r.decryptUserSub(s); decErr != nil {
			return nil, decErr
		}
		subs = append(subs, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.populateUserSubActiveIPCounts(ctx, subs, nowMs); err != nil {
		return nil, err
	}
	return subs, nil
}

// RotateUserSubscriptionToken replaces the token for userID.
func (r *DataRepo) RotateUserSubscriptionToken(ctx context.Context, userID, newToken string, nowMs int64) (*UserSubscription, bool, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	userID = strings.TrimSpace(userID)
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`UPDATE user_subscriptions SET token = ?, updated_at = ? WHERE user_id = ?`,
			strings.TrimSpace(newToken), nowMs, userID,
		)
		if execErr != nil {
			return execErr
		}
		n, _ := res.RowsAffected()
		updated = n > 0
		return nil
	})
	if err != nil || !updated {
		return nil, updated, err
	}
	latest, found, err := r.GetUserSubscriptionByUserID(ctx, userID)
	return latest, found, err
}

// CountUsersByPlan returns bound user counts keyed by plan_id from user_subscriptions.
func (r *DataRepo) CountUsersByPlan(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT plan_id, COUNT(*) FROM user_subscriptions WHERE plan_id IS NOT NULL AND plan_id != '' GROUP BY plan_id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]int)
	for rows.Next() {
		var pid string
		var cnt int
		if err := rows.Scan(&pid, &cnt); err != nil {
			return nil, err
		}
		out[pid] = cnt
	}
	return out, rows.Err()
}

// ListUserIDsByPlanID returns all user IDs whose subscription is bound to planID.
func (r *DataRepo) ListUserIDsByPlanID(ctx context.Context, planID string) ([]string, error) {
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return []string{}, nil
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT user_id FROM user_subscriptions WHERE plan_id = ? ORDER BY user_id ASC`,
		planID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]string, 0)
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		out = append(out, uid)
	}
	return out, rows.Err()
}

// ResetUserSubscriptionUsage clears usage count, first-use activation, IP tracking rows, and resets relative expiry timers.
func (r *DataRepo) ResetUserSubscriptionUsage(ctx context.Context, userID string, nowMs int64) (*UserSubscription, bool, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	userID = strings.TrimSpace(userID)
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`SELECT `+userSubColumns+` FROM user_subscriptions WHERE user_id = ? LIMIT 1`,
			userID,
		)
		sub, scanErr := scanUserSubscription(row, nowMs)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
		if _, decErr := r.decryptUserSub(sub); decErr != nil {
			return decErr
		}
		nextExpires := sub.ExpiresAt
		switch sub.ExpireMode {
		case "after_first_use":
			nextExpires = nil
		case "duration":
			if sub.ExpireDurationSec > 0 {
				exp := nowMs + sub.ExpireDurationSec*1000
				nextExpires = &exp
			}
		}
		if _, execErr := tx.ExecContext(
			txCtx,
			`UPDATE user_subscriptions
			 SET used_count = 0, first_used_at = NULL, expires_at = ?, last_used_at = NULL,
			     last_used_ip = '', last_used_ua = '', updated_at = ?
			 WHERE user_id = ?`,
			nullableInt64Ptr(nextExpires), nowMs, userID,
		); execErr != nil {
			return execErr
		}
		if _, execErr := tx.ExecContext(txCtx, `DELETE FROM user_sub_ips WHERE user_id = ?`, userID); execErr != nil {
			return execErr
		}
		updated = true
		return nil
	})
	if err != nil || !updated {
		return nil, updated, err
	}
	r.ClearPendingUserSubUses(userID)
	latest, found, err := r.GetUserSubscriptionByUserID(ctx, userID)
	return latest, found, err
}

// UpdateUserSubscriptionShortLink persists the short link URL for userID.
func (r *DataRepo) UpdateUserSubscriptionShortLink(ctx context.Context, userID, shortLink string) (bool, error) {
	userID = strings.TrimSpace(userID)
	shortLink = strings.TrimSpace(shortLink)
	if userID == "" {
		return false, nil
	}
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`UPDATE user_subscriptions SET short_link = ?, updated_at = ? WHERE user_id = ?`,
			shortLink, time.Now().UnixMilli(), userID,
		)
		if execErr != nil {
			return execErr
		}
		n, _ := res.RowsAffected()
		updated = n > 0
		return nil
	})
	return updated, err
}

// ListUserSubIPs returns tracked client IPs within the active IP window ordered by last_seen_at descending.
func (r *DataRepo) ListUserSubIPs(ctx context.Context, userID string, ipWindowHours, nowMs int64) ([]UserSubIPRecord, error) {
	if ipWindowHours <= 0 {
		ipWindowHours = 24
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	cutoff := nowMs - ipWindowHours*3600*1000
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT user_id, ip_key, first_seen_at, last_seen_at, hit_count
		 FROM user_sub_ips
		 WHERE user_id = ? AND last_seen_at >= ?
		 ORDER BY last_seen_at DESC`,
		strings.TrimSpace(userID), cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]UserSubIPRecord, 0)
	for rows.Next() {
		var rec UserSubIPRecord
		if scanErr := rows.Scan(&rec.UserID, &rec.IPKey, &rec.FirstSeenAt, &rec.LastSeenAt, &rec.HitCount); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DeleteUserSubIP removes a single tracked client IP entry from a user's subscription.
func (r *DataRepo) DeleteUserSubIP(ctx context.Context, userID, ipKey string) (bool, error) {
	uid := strings.TrimSpace(userID)
	ip := strings.TrimSpace(ipKey)
	if uid == "" || ip == "" {
		return false, nil
	}
	var deleted bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`DELETE FROM user_sub_ips WHERE user_id = ? AND ip_key = ?`,
			uid, ip,
		)
		if execErr != nil {
			return execErr
		}
		n, _ := res.RowsAffected()
		deleted = n > 0
		return nil
	})
	return deleted, err
}

// CheckUserSubIPWindowAllowed runs a read-only preflight check for whether ipKey is within the active IP window quota.
func (r *DataRepo) CheckUserSubIPWindowAllowed(ctx context.Context, userID, ipKey string, maxUniqueIPs, ipWindowHours, nowMs int64) (bool, int, error) {
	if maxUniqueIPs <= 0 {
		return true, 0, nil
	}
	ipKey = strings.TrimSpace(ipKey)
	if ipKey == "" {
		return true, 0, nil
	}
	if ipWindowHours <= 0 {
		ipWindowHours = 24
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	cutoff := nowMs - ipWindowHours*3600*1000

	var activeCount int
	if err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM user_sub_ips WHERE user_id = ? AND last_seen_at >= ?`,
		userID, cutoff,
	).Scan(&activeCount); err != nil {
		return false, 0, err
	}

	var exists int
	if err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM user_sub_ips WHERE user_id = ? AND ip_key = ? AND last_seen_at >= ?`,
		userID, ipKey, cutoff,
	).Scan(&exists); err != nil {
		return false, activeCount, err
	}
	if exists > 0 {
		return true, activeCount, nil
	}
	return int64(activeCount) < maxUniqueIPs, activeCount, nil
}

// ConsumeUserSubscriptionUse atomically validates quota, expiry, and IP window inside BEGIN IMMEDIATE and increments usage.
func (r *DataRepo) ConsumeUserSubscriptionUse(ctx context.Context, in ConsumeUserSubInput) (ConsumeUserSubResult, error) {
	nowMs := in.NowMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	userID := strings.TrimSpace(in.UserID)
	clientIP := strings.TrimSpace(in.ClientIP)
	userAgent := strings.TrimSpace(in.UserAgent)
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}

	var result ConsumeUserSubResult
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`SELECT `+userSubColumns+` FROM user_subscriptions WHERE user_id = ? LIMIT 1`,
			userID,
		)
		sub, scanErr := scanUserSubscription(row, nowMs)
		if errors.Is(scanErr, sql.ErrNoRows) {
			result = ConsumeUserSubResult{Allowed: false, Reason: "not_found"}
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
		if _, decErr := r.decryptUserSub(sub); decErr != nil {
			return decErr
		}

		if sub.ExpiresAt != nil && nowMs >= *sub.ExpiresAt {
			result = ConsumeUserSubResult{Allowed: false, Reason: "expired", Subscription: sub}
			return nil
		}
		effMax := sub.EffectiveMaxUses()
		if effMax > 0 && sub.UsedCount >= effMax {
			reason := "exhausted"
			if sub.BurnAfterRead {
				reason = "burned"
			}
			result = ConsumeUserSubResult{Allowed: false, Reason: reason, Subscription: sub}
			return nil
		}

		if sub.MaxUniqueIPs > 0 && clientIP != "" {
			winHours := sub.IPWindowHours
			if winHours <= 0 {
				winHours = 24
			}
			cutoff := nowMs - winHours*3600*1000
			if _, delErr := tx.ExecContext(
				txCtx,
				`DELETE FROM user_sub_ips WHERE user_id = ? AND last_seen_at < ?`,
				userID, cutoff,
			); delErr != nil {
				return delErr
			}

			var exists int
			if qErr := tx.QueryRowContext(
				txCtx,
				`SELECT COUNT(*) FROM user_sub_ips WHERE user_id = ? AND ip_key = ?`,
				userID, clientIP,
			).Scan(&exists); qErr != nil {
				return qErr
			}
			if exists == 0 {
				var cnt int
				if cErr := tx.QueryRowContext(
					txCtx,
					`SELECT COUNT(*) FROM user_sub_ips WHERE user_id = ?`,
					userID,
				).Scan(&cnt); cErr != nil {
					return cErr
				}
				if int64(cnt) >= sub.MaxUniqueIPs {
					sub.ActiveIPCount = cnt
					result = ConsumeUserSubResult{Allowed: false, Reason: "ip_limit", Subscription: sub}
					return nil
				}
			}

			if _, upErr := tx.ExecContext(
				txCtx,
				`INSERT INTO user_sub_ips (user_id, ip_key, first_seen_at, last_seen_at, hit_count)
				 VALUES (?, ?, ?, ?, 1)
				 ON CONFLICT(user_id, ip_key) DO UPDATE SET
				   last_seen_at = excluded.last_seen_at,
				   hit_count = hit_count + 1`,
				userID, clientIP, nowMs, nowMs,
			); upErr != nil {
				return upErr
			}
			var activeCnt int
			if cErr := tx.QueryRowContext(
				txCtx,
				`SELECT COUNT(*) FROM user_sub_ips WHERE user_id = ?`,
				userID,
			).Scan(&activeCnt); cErr == nil {
				sub.ActiveIPCount = activeCnt
			}
		}

		firstUsedNow := false
		nextFirstUsed := sub.FirstUsedAt
		nextExpiresAt := sub.ExpiresAt
		if nextFirstUsed == nil {
			firstUsedNow = true
			ts := nowMs
			nextFirstUsed = &ts
			if sub.ExpireMode == "after_first_use" && sub.ExpireDurationSec > 0 {
				exp := nowMs + sub.ExpireDurationSec*1000
				nextExpiresAt = &exp
			}
		}

		if _, updErr := tx.ExecContext(
			txCtx,
			`UPDATE user_subscriptions
			 SET used_count = used_count + 1,
			     first_used_at = ?,
			     expires_at = ?,
			     last_used_at = ?,
			     last_used_ip = ?,
			     last_used_ua = ?,
			     updated_at = ?
			 WHERE user_id = ?`,
			nullableInt64Ptr(nextFirstUsed),
			nullableInt64Ptr(nextExpiresAt),
			nowMs,
			clientIP,
			userAgent,
			nowMs,
			userID,
		); updErr != nil {
			return updErr
		}

		sub.UsedCount++
		sub.FirstUsedAt = nextFirstUsed
		sub.ExpiresAt = nextExpiresAt
		lastTs := nowMs
		sub.LastUsedAt = &lastTs
		sub.LastUsedIP = clientIP
		sub.LastUsedUA = userAgent
		sub.UpdatedAt = nowMs
		sub.Status = ComputeUserSubStatus(sub, true, nowMs)
		result = ConsumeUserSubResult{
			Allowed:      true,
			FirstUsedNow: firstUsedNow,
			Subscription: sub,
		}
		return nil
	})
	if err != nil {
		return ConsumeUserSubResult{}, err
	}
	return result, nil
}

// ReplaceAllUserSubscriptionsInTx clears and replaces all user_subscriptions rows inside an existing transaction.
func (r *DataRepo) ReplaceAllUserSubscriptionsInTx(txCtx context.Context, tx *sql.Tx, subs []UserSubscription) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM user_subscriptions`); err != nil {
		return err
	}
	for _, s := range subs {
		normalizeUserSubForWrite(&s)
		if s.UserID == "" || s.Token == "" {
			continue
		}
		encPass, encErr := r.encryptPasscode(s.Passcode)
		if encErr != nil {
			return encErr
		}
		dbSub := s
		dbSub.Passcode = encPass
		if err := upsertUserSubscriptionInTx(txCtx, tx, dbSub); err != nil {
			return err
		}
	}
	return nil
}

// ListAllUserSubIPs exports all tracked user_sub_ips rows ordered deterministically.
func (r *DataRepo) ListAllUserSubIPs(ctx context.Context) ([]UserSubIPRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT user_id, ip_key, first_seen_at, last_seen_at, hit_count
		 FROM user_sub_ips ORDER BY user_id ASC, ip_key ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]UserSubIPRecord, 0)
	for rows.Next() {
		var rec UserSubIPRecord
		if err := rows.Scan(&rec.UserID, &rec.IPKey, &rec.FirstSeenAt, &rec.LastSeenAt, &rec.HitCount); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ReplaceAllUserSubIPsInTx clears and replaces all user_sub_ips rows inside an existing transaction.
func (r *DataRepo) ReplaceAllUserSubIPsInTx(txCtx context.Context, tx *sql.Tx, records []UserSubIPRecord) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM user_sub_ips`); err != nil {
		return err
	}
	for _, rec := range records {
		uid := strings.TrimSpace(rec.UserID)
		ipKey := strings.TrimSpace(rec.IPKey)
		if uid == "" || ipKey == "" {
			continue
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO user_sub_ips (user_id, ip_key, first_seen_at, last_seen_at, hit_count)
			 VALUES (?, ?, ?, ?, ?)`,
			uid, ipKey, rec.FirstSeenAt, rec.LastSeenAt, rec.HitCount,
		); err != nil {
			return err
		}
	}
	return nil
}
