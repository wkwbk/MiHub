package repo

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	SubUserKindStandard  = "standard"
	SubUserKindTemporary = "temporary"
	SubUserKindPublic    = "public"
)

// NormalizeSubUserKind canonicalizes subscription user kind into standard, temporary, or public (defaulting to standard).
func NormalizeSubUserKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SubUserKindTemporary:
		return SubUserKindTemporary
	case SubUserKindPublic:
		return SubUserKindPublic
	default:
		return SubUserKindStandard
	}
}

// GenerateSubUserID creates a unique identifier for a subscription user ("su_<16hex>").
func GenerateSubUserID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "su_" + hex.EncodeToString(b[:])
}

// SubUser represents a decoupled subscription delivery user/outlet in Subscription Hub.
type SubUser struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Kind              string   `json:"kind"`
	Enabled           bool     `json:"enabled"`
	PlanID            string   `json:"planId"`
	Token             string   `json:"token"`
	Tags              []string `json:"tags"`
	BurnAfterRead     bool     `json:"burnAfterRead"`
	MaxUses           int64    `json:"maxUses"`
	UsedCount         int64    `json:"usedCount"`
	GraceSeconds      int64    `json:"graceSeconds"`
	ExpireMode        string   `json:"expireMode"`
	ExpireDurationSec int64    `json:"expireDurationSec"`
	ExpiresAt         *int64   `json:"expiresAt"`
	FirstUsedAt       *int64   `json:"firstUsedAt"`
	Passcode          string   `json:"passcode,omitempty"`
	HasPasscode       bool     `json:"hasPasscode"`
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

// ConsumeSubUserInput holds metadata for consuming a single subscription pull atomically.
type ConsumeSubUserInput struct {
	UserID    string
	ClientIP  string
	UserAgent string
	NowMs     int64
}

// ConsumeSubUserResult describes the atomic outcome of a subscription user pull.
type ConsumeSubUserResult struct {
	Allowed      bool
	Reason       string
	FirstUsedNow bool
	SubUser      *SubUser
}

// SubUserIPRecord represents an active IP entry tracked for a subscription user endpoint.
type SubUserIPRecord struct {
	UserID      string `json:"userId"`
	IPKey       string `json:"ipKey"`
	FirstSeenAt int64  `json:"firstSeenAt"`
	LastSeenAt  int64  `json:"lastSeenAt"`
	HitCount    int64  `json:"hitCount"`
}

// EffectiveMaxUses returns 1 when burn-after-reading is enabled, otherwise MaxUses.
func (u *SubUser) EffectiveMaxUses() int64 {
	if u == nil {
		return 0
	}
	if u.BurnAfterRead {
		return 1
	}
	if u.MaxUses < 0 {
		return 0
	}
	return u.MaxUses
}

// ComputeSubUserStatus evaluates the lifecycle status for a SubUser at nowMs.
func ComputeSubUserStatus(u *SubUser, nowMs int64) string {
	if u == nil || !u.Enabled {
		return "disabled"
	}
	if u.ExpiresAt != nil && nowMs >= *u.ExpiresAt {
		return "expired"
	}
	if eff := u.EffectiveMaxUses(); eff > 0 && u.UsedCount >= eff {
		if u.BurnAfterRead {
			return "burned"
		}
		return "exhausted"
	}
	if u.ExpireMode == "after_first_use" && u.FirstUsedAt == nil {
		return "pending"
	}
	return "active"
}

// GenerateSubUserToken returns a random RFC 4122 lowercase UUID v4 subscription token.
func GenerateSubUserToken() string {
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

const subUserColumns = `
	id, name, description, kind, enabled, COALESCE(plan_id, ''), token, tags_json,
	burn_after_read, max_uses, used_count, grace_seconds,
	expire_mode, expire_duration_sec, expires_at, first_used_at,
	passcode, locked_target, hide_traffic_info, client_policy, allowed_clients,
	max_unique_ips, ip_window_hours, fail_action, short_link,
	notify_on_access, fetch_min_interval, fetch_limit_mode,
	portal_mode, portal_redirect_url, portal_notice,
	last_used_at, last_used_ip, last_used_ua, created_at, updated_at
`

const subUserInsertColumns = `
	id, name, description, kind, enabled, plan_id, token, tags_json,
	burn_after_read, max_uses, used_count, grace_seconds,
	expire_mode, expire_duration_sec, expires_at, first_used_at,
	passcode, locked_target, hide_traffic_info, client_policy, allowed_clients,
	max_unique_ips, ip_window_hours, fail_action, short_link,
	notify_on_access, fetch_min_interval, fetch_limit_mode,
	portal_mode, portal_redirect_url, portal_notice,
	last_used_at, last_used_ip, last_used_ua, created_at, updated_at
`

type subUserRowScanner interface {
	Scan(dest ...any) error
}

func scanSubUser(row subUserRowScanner, nowMs int64) (*SubUser, error) {
	var (
		u                 SubUser
		enabledInt        int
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
		&u.ID,
		&u.Name,
		&u.Description,
		&u.Kind,
		&enabledInt,
		&u.PlanID,
		&u.Token,
		&tagsJSON,
		&burnAfterRead,
		&u.MaxUses,
		&u.UsedCount,
		&u.GraceSeconds,
		&u.ExpireMode,
		&u.ExpireDurationSec,
		&expiresAt,
		&firstUsedAt,
		&u.Passcode,
		&u.LockedTarget,
		&hideTrafficInfo,
		&u.ClientPolicy,
		&allowedClientsRaw,
		&u.MaxUniqueIPs,
		&u.IPWindowHours,
		&u.FailAction,
		&u.ShortLink,
		&notifyOnAccess,
		&fetchMinInterval,
		&u.FetchLimitMode,
		&u.PortalMode,
		&u.PortalRedirectURL,
		&u.PortalNotice,
		&lastUsedAt,
		&u.LastUsedIP,
		&u.LastUsedUA,
		&u.CreatedAt,
		&u.UpdatedAt,
	); err != nil {
		return nil, err
	}
	u.Kind = NormalizeSubUserKind(u.Kind)
	u.Enabled = enabledInt != 0
	u.BurnAfterRead = burnAfterRead != 0
	u.HideTrafficInfo = hideTrafficInfo != 0
	u.NotifyOnAccess = notifyOnAccess != 0
	u.AllowedClients = splitAllowedClients(allowedClientsRaw)
	if strings.TrimSpace(tagsJSON) != "" {
		var tags []string
		if err := json.Unmarshal([]byte(tagsJSON), &tags); err == nil {
			u.Tags = NormalizeTagArray(tags)
		}
	}
	if u.Tags == nil {
		u.Tags = []string{}
	}
	if expiresAt.Valid {
		v := expiresAt.Int64
		u.ExpiresAt = &v
	}
	if firstUsedAt.Valid {
		v := firstUsedAt.Int64
		u.FirstUsedAt = &v
	}
	if fetchMinInterval.Valid {
		v := fetchMinInterval.Int64
		u.FetchMinInterval = &v
	}
	if lastUsedAt.Valid {
		v := lastUsedAt.Int64
		u.LastUsedAt = &v
	}
	if u.ExpireMode == "" {
		u.ExpireMode = "never"
	}
	if u.ClientPolicy == "" {
		u.ClientPolicy = "inherit"
	}
	if u.FailAction == "" {
		u.FailAction = "notice_node"
	}
	if u.PortalMode == "" {
		u.PortalMode = "inherit"
	}
	if u.IPWindowHours <= 0 {
		u.IPWindowHours = 24
	}
	u.HasPasscode = strings.TrimSpace(u.Passcode) != ""
	u.Status = ComputeSubUserStatus(&u, nowMs)
	return &u, nil
}

func normalizeSubUserForWrite(u *SubUser) {
	u.ID = strings.TrimSpace(u.ID)
	u.Name = strings.TrimSpace(u.Name)
	u.Description = strings.TrimSpace(u.Description)
	u.Kind = NormalizeSubUserKind(u.Kind)
	u.PlanID = strings.TrimSpace(u.PlanID)
	u.Token = strings.TrimSpace(u.Token)
	u.Tags = NormalizeTagArray(u.Tags)
	if u.MaxUses < 0 {
		u.MaxUses = 0
	}
	if u.GraceSeconds < 0 {
		u.GraceSeconds = 0
	}
	if u.ExpireMode == "" {
		u.ExpireMode = "never"
	}
	if u.ExpireDurationSec < 0 {
		u.ExpireDurationSec = 0
	}
	if u.ClientPolicy == "" {
		u.ClientPolicy = "inherit"
	}
	if u.MaxUniqueIPs < 0 {
		u.MaxUniqueIPs = 0
	}
	if u.IPWindowHours <= 0 {
		u.IPWindowHours = 24
	}
	if u.FailAction == "" {
		u.FailAction = "notice_node"
	}
	u.FetchLimitMode = strings.ToLower(strings.TrimSpace(u.FetchLimitMode))
	if u.FetchLimitMode != "cache" && u.FetchLimitMode != "strict" {
		u.FetchLimitMode = ""
	}
	if u.FetchMinInterval != nil {
		v := *u.FetchMinInterval
		if v < 0 {
			v = 0
		} else if v > 1440 {
			v = 1440
		}
		u.FetchMinInterval = &v
	}
	u.PortalMode = strings.ToLower(strings.TrimSpace(u.PortalMode))
	switch u.PortalMode {
	case "inherit", "portal", "redirect", "raw":
	default:
		u.PortalMode = "inherit"
	}
	u.PortalRedirectURL = strings.TrimSpace(u.PortalRedirectURL)
	u.PortalNotice = strings.TrimSpace(u.PortalNotice)
	u.LockedTarget = strings.ToLower(strings.TrimSpace(u.LockedTarget))
	u.ShortLink = strings.TrimSpace(u.ShortLink)
	u.AllowedClients = splitAllowedClients(joinAllowedClients(u.AllowedClients))
	u.HasPasscode = strings.TrimSpace(u.Passcode) != ""
}

func upsertSubUserInTx(txCtx context.Context, tx *sql.Tx, u SubUser) error {
	tagsRaw, _ := json.Marshal(NormalizeTagArray(u.Tags))
	_, err := tx.ExecContext(
		txCtx,
		`INSERT INTO sub_users (`+subUserInsertColumns+`)
		 VALUES (?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
		     name = excluded.name,
		     description = excluded.description,
		     kind = excluded.kind,
		     enabled = excluded.enabled,
		     plan_id = excluded.plan_id,
		     token = excluded.token,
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
		     short_link = CASE WHEN excluded.short_link != '' THEN excluded.short_link ELSE sub_users.short_link END,
		     notify_on_access = excluded.notify_on_access,
		     fetch_min_interval = excluded.fetch_min_interval,
		     fetch_limit_mode = excluded.fetch_limit_mode,
		     portal_mode = excluded.portal_mode,
		     portal_redirect_url = excluded.portal_redirect_url,
		     portal_notice = excluded.portal_notice,
		     updated_at = excluded.updated_at`,
		u.ID,
		u.Name,
		u.Description,
		u.Kind,
		boolToInt(u.Enabled),
		u.PlanID,
		u.Token,
		string(tagsRaw),
		boolToInt(u.BurnAfterRead),
		u.MaxUses,
		u.UsedCount,
		u.GraceSeconds,
		u.ExpireMode,
		u.ExpireDurationSec,
		nullableInt64Ptr(u.ExpiresAt),
		nullableInt64Ptr(u.FirstUsedAt),
		u.Passcode,
		u.LockedTarget,
		boolToInt(u.HideTrafficInfo),
		u.ClientPolicy,
		joinAllowedClients(u.AllowedClients),
		u.MaxUniqueIPs,
		u.IPWindowHours,
		u.FailAction,
		u.ShortLink,
		boolToInt(u.NotifyOnAccess),
		nullableInt64Ptr(u.FetchMinInterval),
		u.FetchLimitMode,
		u.PortalMode,
		u.PortalRedirectURL,
		u.PortalNotice,
		nullableInt64Ptr(u.LastUsedAt),
		u.LastUsedIP,
		u.LastUsedUA,
		u.CreatedAt,
		u.UpdatedAt,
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

func (r *DataRepo) decryptSubUser(u *SubUser) (*SubUser, error) {
	if u == nil {
		return nil, nil
	}
	dec, err := r.decryptPasscode(u.Passcode)
	if err != nil {
		return nil, fmt.Errorf("decrypt sub user %q passcode: %w", u.ID, err)
	}
	u.Passcode = dec
	u.HasPasscode = strings.TrimSpace(u.Passcode) != ""
	return u, nil
}

// MigratePlaintextPasscodes encrypts any legacy plaintext sub_users.passcode rows in place.
func (r *DataRepo) MigratePlaintextPasscodes(ctx context.Context) error {
	if r == nil || r.keyring == nil {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(txCtx, `SELECT id, passcode FROM sub_users WHERE passcode != ''`)
		if err != nil {
			return err
		}
		type item struct {
			id       string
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
				updates = append(updates, item{id: uid, passcode: enc})
			}
		}
		if rErr := rows.Err(); rErr != nil {
			rows.Close()
			return rErr
		}
		rows.Close()
		for _, upd := range updates {
			if _, execErr := tx.ExecContext(txCtx, `UPDATE sub_users SET passcode = ? WHERE id = ?`, upd.passcode, upd.id); execErr != nil {
				return execErr
			}
		}
		return nil
	})
}

// CreateSubUser creates a new decoupled subscription user, generating an ID and token if omitted.
func (r *DataRepo) CreateSubUser(ctx context.Context, u SubUser) (*SubUser, error) {
	if strings.TrimSpace(u.ID) == "" {
		u.ID = GenerateSubUserID()
	}
	return r.UpsertSubUser(ctx, u)
}

// UpsertSubUser persists or updates a sub_users row.
func (r *DataRepo) UpsertSubUser(ctx context.Context, u SubUser) (*SubUser, error) {
	nowMs := time.Now().UnixMilli()
	if strings.TrimSpace(u.ID) == "" {
		u.ID = GenerateSubUserID()
	}
	if strings.TrimSpace(u.Token) == "" {
		u.Token = GenerateSubUserToken()
	}
	if u.CreatedAt <= 0 {
		u.CreatedAt = nowMs
	}
	if u.UpdatedAt <= 0 {
		u.UpdatedAt = nowMs
	}
	normalizeSubUserForWrite(&u)
	if u.ID == "" {
		return nil, fmt.Errorf("id is required")
	}
	encPass, err := r.encryptPasscode(u.Passcode)
	if err != nil {
		return nil, err
	}
	dbUser := u
	dbUser.Passcode = encPass

	if err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return upsertSubUserInTx(txCtx, tx, dbUser)
	}); err != nil {
		return nil, err
	}
	saved, found, err := r.GetSubUserByID(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if !found {
		return &u, nil
	}
	return saved, nil
}

// DeleteSubUser deletes a subscription user by ID (cascading sub_user_ips and sub_user_short_links).
func (r *DataRepo) DeleteSubUser(ctx context.Context, id string) (bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	var deleted bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(txCtx, `DELETE FROM sub_users WHERE id = ?`, id)
		if execErr != nil {
			return execErr
		}
		n, _ := res.RowsAffected()
		deleted = n > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	if deleted {
		r.ClearPendingSubUserUses(id)
	}
	return deleted, nil
}

// GetSubUserByID loads a SubUser by ID.
func (r *DataRepo) GetSubUserByID(ctx context.Context, id string) (*SubUser, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, false, nil
	}
	nowMs := time.Now().UnixMilli()
	row := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT `+subUserColumns+` FROM sub_users WHERE id = ? LIMIT 1`,
		id,
	)
	u, err := scanSubUser(row, nowMs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get sub user %q: %w", id, err)
	}
	if _, decErr := r.decryptSubUser(u); decErr != nil {
		return nil, true, decErr
	}
	r.overlaySubUserUsage(u)
	u.Status = ComputeSubUserStatus(u, nowMs)
	return u, true, nil
}

// GetSubUserByToken resolves a SubUser by token (case-insensitive).
func (r *DataRepo) GetSubUserByToken(ctx context.Context, token string) (*SubUser, bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, false, nil
	}
	nowMs := time.Now().UnixMilli()
	row := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT `+subUserColumns+` FROM sub_users WHERE token = ? COLLATE NOCASE LIMIT 1`,
		token,
	)
	u, err := scanSubUser(row, nowMs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get sub user by token %q: %w", token, err)
	}
	if _, decErr := r.decryptSubUser(u); decErr != nil {
		return nil, true, decErr
	}
	r.overlaySubUserUsage(u)
	u.Status = ComputeSubUserStatus(u, nowMs)
	return u, true, nil
}

// SubUserTokenExists reports whether token is already claimed by sub_users.
func (r *DataRepo) SubUserTokenExists(ctx context.Context, token, excludeID string) (bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return false, nil
	}
	var count int
	if err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM sub_users WHERE token = ? COLLATE NOCASE AND id != ?`,
		token, strings.TrimSpace(excludeID),
	).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *DataRepo) populateSubUserActiveIPCounts(ctx context.Context, users []SubUser, nowMs int64) error {
	if len(users) == 0 {
		return nil
	}
	cutoffs := make(map[string]int64, len(users))
	var firstCutoff int64
	uniformCutoff := true
	minCutoff := int64(0)
	for i := range users {
		winHours := users[i].IPWindowHours
		if winHours <= 0 {
			winHours = 24
		}
		cutoff := nowMs - winHours*3600*1000
		cutoffs[users[i].ID] = cutoff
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

	countsByUserID := make(map[string]int, len(users))
	const chunkSize = 200
	for start := 0; start < len(users); start += chunkSize {
		end := start + chunkSize
		if end > len(users) {
			end = len(users)
		}
		chunk := users[start:end]
		chunkIDs := make([]string, len(chunk))
		for i := range chunk {
			chunkIDs[i] = chunk[i].ID
		}
		placeholders, args := sqlInClause(nil, chunkIDs)
		if uniformCutoff {
			args = append(args, firstCutoff)
			cntRows, err := r.db.Reader.QueryContext(
				ctx,
				fmt.Sprintf(`SELECT user_id, COUNT(*) FROM sub_user_ips WHERE user_id IN (%s) AND last_seen_at >= ? GROUP BY user_id`, placeholders),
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
				fmt.Sprintf(`SELECT user_id, last_seen_at FROM sub_user_ips WHERE user_id IN (%s) AND last_seen_at >= ?`, placeholders),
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
	for i := range users {
		users[i].ActiveIPCount = countsByUserID[users[i].ID]
		r.overlaySubUserUsage(&users[i])
		users[i].Status = ComputeSubUserStatus(&users[i], nowMs)
	}
	return nil
}

// ListAllSubUsers returns all sub_users rows with decrypted passcodes, active IP counts, and usage overlays.
func (r *DataRepo) ListAllSubUsers(ctx context.Context, nowMs int64) ([]SubUser, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT `+subUserColumns+` FROM sub_users ORDER BY created_at ASC, id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]SubUser, 0)
	for rows.Next() {
		u, scanErr := scanSubUser(rows, nowMs)
		if scanErr != nil {
			return nil, scanErr
		}
		if _, decErr := r.decryptSubUser(u); decErr != nil {
			return nil, decErr
		}
		users = append(users, *u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.populateSubUserActiveIPCounts(ctx, users, nowMs); err != nil {
		return nil, err
	}
	return users, nil
}

// RotateSubUserToken replaces the token for id.
func (r *DataRepo) RotateSubUserToken(ctx context.Context, id, newToken string, nowMs int64) (*SubUser, bool, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	id = strings.TrimSpace(id)
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`UPDATE sub_users SET token = ?, updated_at = ? WHERE id = ?`,
			strings.TrimSpace(newToken), nowMs, id,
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
	latest, found, err := r.GetSubUserByID(ctx, id)
	return latest, found, err
}

// CountSubUsersByPlan returns bound subscription user counts keyed by plan_id from sub_users.
func (r *DataRepo) CountSubUsersByPlan(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT plan_id, COUNT(*) FROM sub_users WHERE plan_id IS NOT NULL AND plan_id != '' GROUP BY plan_id`,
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

// ListSubUserIDsByPlanID returns all subscription user IDs bound to planID.
func (r *DataRepo) ListSubUserIDsByPlanID(ctx context.Context, planID string) ([]string, error) {
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return []string{}, nil
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT id FROM sub_users WHERE plan_id = ? ORDER BY id ASC`,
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

// ResetSubUserUsage clears usage count, first-use activation, IP tracking rows, and resets relative expiry timers.
func (r *DataRepo) ResetSubUserUsage(ctx context.Context, id string, nowMs int64) (*SubUser, bool, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	id = strings.TrimSpace(id)
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`SELECT `+subUserColumns+` FROM sub_users WHERE id = ? LIMIT 1`,
			id,
		)
		u, scanErr := scanSubUser(row, nowMs)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
		if _, decErr := r.decryptSubUser(u); decErr != nil {
			return decErr
		}
		nextExpires := u.ExpiresAt
		switch u.ExpireMode {
		case "after_first_use":
			nextExpires = nil
		case "duration":
			if u.ExpireDurationSec > 0 {
				exp := nowMs + u.ExpireDurationSec*1000
				nextExpires = &exp
			}
		}
		if _, execErr := tx.ExecContext(
			txCtx,
			`UPDATE sub_users
			 SET used_count = 0, first_used_at = NULL, expires_at = ?, last_used_at = NULL,
			     last_used_ip = '', last_used_ua = '', updated_at = ?
			 WHERE id = ?`,
			nullableInt64Ptr(nextExpires), nowMs, id,
		); execErr != nil {
			return execErr
		}
		if _, execErr := tx.ExecContext(txCtx, `DELETE FROM sub_user_ips WHERE user_id = ?`, id); execErr != nil {
			return execErr
		}
		updated = true
		return nil
	})
	if err != nil || !updated {
		return nil, updated, err
	}
	r.ClearPendingSubUserUses(id)
	latest, found, err := r.GetSubUserByID(ctx, id)
	return latest, found, err
}

// UpdateSubUserShortLink persists the short link URL for id.
func (r *DataRepo) UpdateSubUserShortLink(ctx context.Context, id, shortLink string) (bool, error) {
	id = strings.TrimSpace(id)
	shortLink = strings.TrimSpace(shortLink)
	if id == "" {
		return false, nil
	}
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`UPDATE sub_users SET short_link = ?, updated_at = ? WHERE id = ?`,
			shortLink, time.Now().UnixMilli(), id,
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

// ListSubUserIPs returns tracked client IPs within the active IP window ordered by last_seen_at descending.
func (r *DataRepo) ListSubUserIPs(ctx context.Context, userID string, ipWindowHours, nowMs int64) ([]SubUserIPRecord, error) {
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
		 FROM sub_user_ips
		 WHERE user_id = ? AND last_seen_at >= ?
		 ORDER BY last_seen_at DESC`,
		strings.TrimSpace(userID), cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SubUserIPRecord, 0)
	for rows.Next() {
		var rec SubUserIPRecord
		if scanErr := rows.Scan(&rec.UserID, &rec.IPKey, &rec.FirstSeenAt, &rec.LastSeenAt, &rec.HitCount); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// KickSubUserIP removes a single tracked client IP entry from a subscription user.
func (r *DataRepo) KickSubUserIP(ctx context.Context, userID, ipKey string) (bool, error) {
	uid := strings.TrimSpace(userID)
	ip := strings.TrimSpace(ipKey)
	if uid == "" || ip == "" {
		return false, nil
	}
	var deleted bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`DELETE FROM sub_user_ips WHERE user_id = ? AND ip_key = ?`,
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

// ClearSubUserIPs removes all tracked client IP entries for a subscription user.
func (r *DataRepo) ClearSubUserIPs(ctx context.Context, userID string) (int64, error) {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		return 0, nil
	}
	var deleted int64
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`DELETE FROM sub_user_ips WHERE user_id = ?`,
			uid,
		)
		if execErr != nil {
			return execErr
		}
		deleted, _ = res.RowsAffected()
		return nil
	})
	return deleted, err
}

// CheckSubUserIPWindowAllowed runs a read-only preflight check for whether ipKey is within the active IP window quota.
func (r *DataRepo) CheckSubUserIPWindowAllowed(ctx context.Context, userID, ipKey string, maxUniqueIPs, ipWindowHours, nowMs int64) (bool, int, error) {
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
		`SELECT COUNT(*) FROM sub_user_ips WHERE user_id = ? AND last_seen_at >= ?`,
		userID, cutoff,
	).Scan(&activeCount); err != nil {
		return false, 0, err
	}

	var exists int
	if err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM sub_user_ips WHERE user_id = ? AND ip_key = ? AND last_seen_at >= ?`,
		userID, ipKey, cutoff,
	).Scan(&exists); err != nil {
		return false, activeCount, err
	}
	if exists > 0 {
		return true, activeCount, nil
	}
	return int64(activeCount) < maxUniqueIPs, activeCount, nil
}

// ConsumeSubUser atomically validates enabled status, quota, expiry, and IP window inside BEGIN IMMEDIATE and increments usage.
func (r *DataRepo) ConsumeSubUser(ctx context.Context, in ConsumeSubUserInput) (ConsumeSubUserResult, error) {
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

	var result ConsumeSubUserResult
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`SELECT `+subUserColumns+` FROM sub_users WHERE id = ? LIMIT 1`,
			userID,
		)
		u, scanErr := scanSubUser(row, nowMs)
		if errors.Is(scanErr, sql.ErrNoRows) {
			result = ConsumeSubUserResult{Allowed: false, Reason: "not_found"}
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
		if _, decErr := r.decryptSubUser(u); decErr != nil {
			return decErr
		}

		if !u.Enabled {
			result = ConsumeSubUserResult{Allowed: false, Reason: "disabled", SubUser: u}
			return nil
		}
		if u.ExpiresAt != nil && nowMs >= *u.ExpiresAt {
			result = ConsumeSubUserResult{Allowed: false, Reason: "expired", SubUser: u}
			return nil
		}
		effMax := u.EffectiveMaxUses()
		if effMax > 0 && u.UsedCount >= effMax {
			if u.BurnAfterRead && u.GraceSeconds > 0 && u.FirstUsedAt != nil && nowMs-*u.FirstUsedAt <= u.GraceSeconds*1000 && clientIP != "" && u.LastUsedIP == clientIP {
				// Within burn-after-read grace window from same IP: allow without failing.
			} else {
				reason := "exhausted"
				if u.BurnAfterRead {
					reason = "burned"
				}
				result = ConsumeSubUserResult{Allowed: false, Reason: reason, SubUser: u}
				return nil
			}
		}

		if u.MaxUniqueIPs > 0 && clientIP != "" {
			winHours := u.IPWindowHours
			if winHours <= 0 {
				winHours = 24
			}
			cutoff := nowMs - winHours*3600*1000
			if _, delErr := tx.ExecContext(
				txCtx,
				`DELETE FROM sub_user_ips WHERE user_id = ? AND last_seen_at < ?`,
				userID, cutoff,
			); delErr != nil {
				return delErr
			}

			var exists int
			if qErr := tx.QueryRowContext(
				txCtx,
				`SELECT COUNT(*) FROM sub_user_ips WHERE user_id = ? AND ip_key = ?`,
				userID, clientIP,
			).Scan(&exists); qErr != nil {
				return qErr
			}
			if exists == 0 {
				var cnt int
				if cErr := tx.QueryRowContext(
					txCtx,
					`SELECT COUNT(*) FROM sub_user_ips WHERE user_id = ?`,
					userID,
				).Scan(&cnt); cErr != nil {
					return cErr
				}
				if int64(cnt) >= u.MaxUniqueIPs {
					u.ActiveIPCount = cnt
					result = ConsumeSubUserResult{Allowed: false, Reason: "ip_limit", SubUser: u}
					return nil
				}
			}

			if _, upErr := tx.ExecContext(
				txCtx,
				`INSERT INTO sub_user_ips (user_id, ip_key, first_seen_at, last_seen_at, hit_count)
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
				`SELECT COUNT(*) FROM sub_user_ips WHERE user_id = ?`,
				userID,
			).Scan(&activeCnt); cErr == nil {
				u.ActiveIPCount = activeCnt
			}
		}

		firstUsedNow := false
		nextFirstUsed := u.FirstUsedAt
		nextExpiresAt := u.ExpiresAt
		if nextFirstUsed == nil {
			firstUsedNow = true
			ts := nowMs
			nextFirstUsed = &ts
			if u.ExpireMode == "after_first_use" && u.ExpireDurationSec > 0 {
				exp := nowMs + u.ExpireDurationSec*1000
				nextExpiresAt = &exp
			}
		}

		if _, updErr := tx.ExecContext(
			txCtx,
			`UPDATE sub_users
			 SET used_count = used_count + 1,
			     first_used_at = ?,
			     expires_at = ?,
			     last_used_at = ?,
			     last_used_ip = ?,
			     last_used_ua = ?,
			     updated_at = ?
			 WHERE id = ?`,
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

		u.UsedCount++
		u.FirstUsedAt = nextFirstUsed
		u.ExpiresAt = nextExpiresAt
		lastTs := nowMs
		u.LastUsedAt = &lastTs
		u.LastUsedIP = clientIP
		u.LastUsedUA = userAgent
		u.UpdatedAt = nowMs
		u.Status = ComputeSubUserStatus(u, nowMs)
		result = ConsumeSubUserResult{
			Allowed:      true,
			FirstUsedNow: firstUsedNow,
			SubUser:      u,
		}
		return nil
	})
	if err != nil {
		return ConsumeSubUserResult{}, err
	}
	return result, nil
}

// ReplaceAllSubUsersInTx clears and replaces all sub_users rows inside an existing transaction.
func (r *DataRepo) ReplaceAllSubUsersInTx(txCtx context.Context, tx *sql.Tx, users []SubUser) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM sub_users`); err != nil {
		return err
	}
	for _, u := range users {
		normalizeSubUserForWrite(&u)
		if u.ID == "" || u.Token == "" {
			continue
		}
		encPass, encErr := r.encryptPasscode(u.Passcode)
		if encErr != nil {
			return encErr
		}
		dbUser := u
		dbUser.Passcode = encPass
		if err := upsertSubUserInTx(txCtx, tx, dbUser); err != nil {
			return err
		}
	}
	return nil
}

// ListAllSubUserIPs exports all tracked sub_user_ips rows ordered deterministically.
func (r *DataRepo) ListAllSubUserIPs(ctx context.Context) ([]SubUserIPRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT user_id, ip_key, first_seen_at, last_seen_at, hit_count
		 FROM sub_user_ips ORDER BY user_id ASC, ip_key ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]SubUserIPRecord, 0)
	for rows.Next() {
		var rec SubUserIPRecord
		if err := rows.Scan(&rec.UserID, &rec.IPKey, &rec.FirstSeenAt, &rec.LastSeenAt, &rec.HitCount); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ReplaceAllSubUserIPsInTx clears and replaces all sub_user_ips rows inside an existing transaction.
func (r *DataRepo) ReplaceAllSubUserIPsInTx(txCtx context.Context, tx *sql.Tx, records []SubUserIPRecord) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM sub_user_ips`); err != nil {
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
			`INSERT INTO sub_user_ips (user_id, ip_key, first_seen_at, last_seen_at, hit_count)
			 VALUES (?, ?, ?, ?, ?)`,
			uid, ipKey, rec.FirstSeenAt, rec.LastSeenAt, rec.HitCount,
		); err != nil {
			return err
		}
	}
	return nil
}
