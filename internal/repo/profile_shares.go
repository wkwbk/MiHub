package repo

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	ShareKindTemporary = "temporary"
	ShareKindMember    = "member"
)

// ProfileShare represents an independent share link bound to a profile with its own lifecycle and limits.
type ProfileShare struct {
	ID                string   `json:"id"`
	ProfileID         string   `json:"profileId"`
	Token             string   `json:"token"`
	ShareKind         string   `json:"shareKind"`
	MemberID          string   `json:"memberId,omitempty"`
	Remark            string   `json:"remark"`
	DisplayName       string   `json:"displayName"`
	Enabled           bool     `json:"enabled"`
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
	LastUsedAt        *int64   `json:"lastUsedAt"`
	LastUsedIP        string   `json:"lastUsedIp"`
	LastUsedUA        string   `json:"lastUsedUa"`
	CreatedAt         int64    `json:"createdAt"`
	UpdatedAt         int64    `json:"updatedAt"`
	ActiveIPCount     int      `json:"activeIpCount"`
	Status            string   `json:"status"`
}

// ConsumeShareInput holds metadata for consuming a single share pull atomically.
type ConsumeShareInput struct {
	ShareID   string
	ClientIP  string
	UserAgent string
	NowMs     int64
}

// ConsumeShareResult describes the atomic outcome of a share consumption attempt.
type ConsumeShareResult struct {
	Allowed bool
	Reason  string
	Share   *ProfileShare
}

// ProfileShareIPRecord represents an active IP entry tracked for a share link.
type ProfileShareIPRecord struct {
	ShareID     string `json:"shareId"`
	IPKey       string `json:"ipKey"`
	FirstSeenAt int64  `json:"firstSeenAt"`
	LastSeenAt  int64  `json:"lastSeenAt"`
	HitCount    int64  `json:"hitCount"`
}

// EffectiveMaxUses returns 1 when burn-after-reading is enabled, otherwise MaxUses.
func (s *ProfileShare) EffectiveMaxUses() int64 {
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

// ComputeProfileShareStatus evaluates the current lifecycle status for a share record at nowMs.
func ComputeProfileShareStatus(s *ProfileShare, nowMs int64) string {
	if s == nil || !s.Enabled {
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

// GenerateProfileShareToken returns a random sh_<16 hex> share token.
func GenerateProfileShareToken() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "sh_" + hex.EncodeToString(b[:])
}

// GenerateProfileShareID returns a random shr_<16 hex> identifier.
func GenerateProfileShareID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "shr_" + hex.EncodeToString(b[:])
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
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []string{}
	}
	parts := strings.Split(trimmed, ",")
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

const profileShareColumns = `id, profile_id, token, share_kind, member_id, remark, display_name, enabled, burn_after_read, max_uses, used_count,
	grace_seconds, expire_mode, expire_duration_sec, expires_at, first_used_at, passcode, locked_target,
	hide_traffic_info, client_policy, allowed_clients, max_unique_ips, ip_window_hours, fail_action,
	last_used_at, last_used_ip, last_used_ua, created_at, updated_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProfileShare(sc rowScanner, nowMs int64) (*ProfileShare, error) {
	var s ProfileShare
	var enabledInt, burnInt, hideTrafficInt int
	var expiresAt, firstUsedAt, lastUsedAt sql.NullInt64
	var allowedRaw string
	err := sc.Scan(
		&s.ID,
		&s.ProfileID,
		&s.Token,
		&s.ShareKind,
		&s.MemberID,
		&s.Remark,
		&s.DisplayName,
		&enabledInt,
		&burnInt,
		&s.MaxUses,
		&s.UsedCount,
		&s.GraceSeconds,
		&s.ExpireMode,
		&s.ExpireDurationSec,
		&expiresAt,
		&firstUsedAt,
		&s.Passcode,
		&s.LockedTarget,
		&hideTrafficInt,
		&s.ClientPolicy,
		&allowedRaw,
		&s.MaxUniqueIPs,
		&s.IPWindowHours,
		&s.FailAction,
		&lastUsedAt,
		&s.LastUsedIP,
		&s.LastUsedUA,
		&s.CreatedAt,
		&s.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	s.Enabled = enabledInt != 0
	s.BurnAfterRead = burnInt != 0
	s.HideTrafficInfo = hideTrafficInt != 0
	if expiresAt.Valid {
		v := expiresAt.Int64
		s.ExpiresAt = &v
	}
	if firstUsedAt.Valid {
		v := firstUsedAt.Int64
		s.FirstUsedAt = &v
	}
	if lastUsedAt.Valid {
		v := lastUsedAt.Int64
		s.LastUsedAt = &v
	}
	s.AllowedClients = splitAllowedClients(allowedRaw)
	s.MemberID = strings.TrimSpace(s.MemberID)
	s.ShareKind = normalizeShareKind(s.ShareKind, s.MemberID)
	if s.ExpireMode == "" {
		s.ExpireMode = "never"
	}
	if s.ClientPolicy == "" {
		s.ClientPolicy = "inherit"
	}
	if s.FailAction == "" {
		s.FailAction = "disguise"
	}
	if s.IPWindowHours <= 0 {
		s.IPWindowHours = 24
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	s.Status = ComputeProfileShareStatus(&s, nowMs)
	return &s, nil
}

func normalizeShareKind(kind, memberID string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case ShareKindMember:
		return ShareKindMember
	case ShareKindTemporary:
		return ShareKindTemporary
	default:
		if strings.TrimSpace(memberID) != "" {
			return ShareKindMember
		}
		return ShareKindTemporary
	}
}

func normalizeShareForWrite(s *ProfileShare) {
	s.MemberID = strings.TrimSpace(s.MemberID)
	s.ShareKind = normalizeShareKind(s.ShareKind, s.MemberID)
	if s.AllowedClients == nil {
		s.AllowedClients = []string{}
	}
	if s.ExpireMode == "" {
		s.ExpireMode = "never"
	}
	if s.ClientPolicy == "" {
		s.ClientPolicy = "inherit"
	}
	if s.FailAction == "" {
		s.FailAction = "disguise"
	}
	if s.IPWindowHours <= 0 {
		s.IPWindowHours = 24
	}
	if s.BurnAfterRead {
		s.MaxUses = 1
	} else if s.MaxUses < 0 {
		s.MaxUses = 0
	}
	if s.GraceSeconds < 0 {
		s.GraceSeconds = 0
	}
}

func insertProfileShareInTx(txCtx context.Context, tx *sql.Tx, s ProfileShare) error {
	normalizeShareForWrite(&s)
	_, err := tx.ExecContext(
		txCtx,
		`INSERT INTO profile_shares (`+profileShareColumns+`)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID,
		s.ProfileID,
		s.Token,
		s.ShareKind,
		s.MemberID,
		s.Remark,
		s.DisplayName,
		boolToInt(s.Enabled),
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

func (r *DataRepo) decryptShare(s *ProfileShare) (*ProfileShare, error) {
	if s == nil {
		return nil, nil
	}
	dec, err := r.decryptPasscode(s.Passcode)
	if err != nil {
		return nil, fmt.Errorf("decrypt share %q passcode: %w", s.ID, err)
	}
	s.Passcode = dec
	return s, nil
}

// MigratePlaintextSharePasscodes encrypts any legacy plaintext profile_shares.passcode rows in place.
func (r *DataRepo) MigratePlaintextSharePasscodes(ctx context.Context) error {
	if r == nil || r.keyring == nil {
		return nil
	}
	return r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(txCtx, `SELECT id, passcode FROM profile_shares WHERE passcode != ''`)
		if err != nil {
			return err
		}
		type item struct {
			id       string
			passcode string
		}
		var updates []item
		for rows.Next() {
			var id, pc string
			if scanErr := rows.Scan(&id, &pc); scanErr != nil {
				rows.Close()
				return scanErr
			}
			if enc, changed, encErr := r.keyring.EnsureEncrypted(pc); encErr != nil {
				rows.Close()
				return encErr
			} else if changed {
				updates = append(updates, item{id: id, passcode: enc})
			}
		}
		if rErr := rows.Err(); rErr != nil {
			rows.Close()
			return rErr
		}
		rows.Close()
		for _, upd := range updates {
			if _, execErr := tx.ExecContext(txCtx, `UPDATE profile_shares SET passcode = ? WHERE id = ?`, upd.passcode, upd.id); execErr != nil {
				return execErr
			}
		}
		return nil
	})
}

// CreateProfileShare persists a new profile share row.
func (r *DataRepo) CreateProfileShare(ctx context.Context, share ProfileShare) (*ProfileShare, error) {
	nowMs := time.Now().UnixMilli()
	if strings.TrimSpace(share.ID) == "" {
		share.ID = GenerateProfileShareID()
	}
	if strings.TrimSpace(share.Token) == "" {
		share.Token = GenerateProfileShareToken()
	}
	if share.CreatedAt <= 0 {
		share.CreatedAt = nowMs
	}
	if share.UpdatedAt <= 0 {
		share.UpdatedAt = nowMs
	}
	normalizeShareForWrite(&share)
	encPass, err := r.encryptPasscode(share.Passcode)
	if err != nil {
		return nil, err
	}
	dbShare := share
	dbShare.Passcode = encPass

	if err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		return insertProfileShareInTx(txCtx, tx, dbShare)
	}); err != nil {
		return nil, err
	}
	created, found, err := r.GetProfileShareByID(ctx, share.ID)
	if err != nil {
		return nil, err
	}
	if !found {
		return &share, nil
	}
	return created, nil
}

// GetProfileShareByID loads a single profile share by its ID.
func (r *DataRepo) GetProfileShareByID(ctx context.Context, id string) (*ProfileShare, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, false, nil
	}
	row := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT `+profileShareColumns+` FROM profile_shares WHERE id = ? LIMIT 1`,
		id,
	)
	s, err := scanProfileShare(row, time.Now().UnixMilli())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get profile share %q: %w", id, err)
	}
	if _, decErr := r.decryptShare(s); decErr != nil {
		return nil, true, decErr
	}
	r.overlayShareUsage(s)
	return s, true, nil
}

// GetProfileShareByToken resolves a profile share by token (case-insensitive).
func (r *DataRepo) GetProfileShareByToken(ctx context.Context, token string) (*ProfileShare, bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, false, nil
	}
	row := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT `+profileShareColumns+` FROM profile_shares WHERE token = ? COLLATE NOCASE LIMIT 1`,
		token,
	)
	s, err := scanProfileShare(row, time.Now().UnixMilli())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get profile share by token %q: %w", token, err)
	}
	if _, decErr := r.decryptShare(s); decErr != nil {
		return nil, true, decErr
	}
	r.overlayShareUsage(s)
	return s, true, nil
}

// ShareTokenExists reports whether token is already used by any profile share (excluding excludeShareID).
func (r *DataRepo) ShareTokenExists(ctx context.Context, token, excludeShareID string) (bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return false, nil
	}
	var count int
	err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM profile_shares WHERE token = ? COLLATE NOCASE AND id != ?`,
		token, strings.TrimSpace(excludeShareID),
	).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// ListProfileSharesByProfileID returns all shares belonging to profileID with active IP window counts and status.
func (r *DataRepo) ListProfileSharesByProfileID(ctx context.Context, profileID string, nowMs int64) ([]ProfileShare, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return []ProfileShare{}, nil
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT `+profileShareColumns+` FROM profile_shares WHERE profile_id = ? ORDER BY created_at DESC, id DESC`,
		profileID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	shares := make([]ProfileShare, 0)
	for rows.Next() {
		s, err := scanProfileShare(rows, nowMs)
		if err != nil {
			return nil, err
		}
		if _, decErr := r.decryptShare(s); decErr != nil {
			return nil, decErr
		}
		shares = append(shares, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(shares) == 0 {
		return shares, nil
	}

	cutoffs := make(map[string]int64, len(shares))
	var firstCutoff int64
	uniformCutoff := true
	minCutoff := int64(0)
	for i := range shares {
		winHours := shares[i].IPWindowHours
		if winHours <= 0 {
			winHours = 24
		}
		cutoff := nowMs - winHours*3600*1000
		cutoffs[shares[i].ID] = cutoff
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

	countsByShareID := make(map[string]int, len(shares))
	const chunkSize = 200
	for start := 0; start < len(shares); start += chunkSize {
		end := start + chunkSize
		if end > len(shares) {
			end = len(shares)
		}
		chunk := shares[start:end]
		chunkIDs := make([]string, len(chunk))
		for i := range chunk {
			chunkIDs[i] = chunk[i].ID
		}
		placeholders, args := sqlInClause(nil, chunkIDs)
		if uniformCutoff {
			args = append(args, firstCutoff)
			cntRows, err := r.db.Reader.QueryContext(
				ctx,
				fmt.Sprintf(`SELECT share_id, COUNT(*) FROM profile_share_ips WHERE share_id IN (%s) AND last_seen_at >= ? GROUP BY share_id`, placeholders),
				args...,
			)
			if err != nil {
				return nil, err
			}
			for cntRows.Next() {
				var shareID string
				var cnt int
				if scanErr := cntRows.Scan(&shareID, &cnt); scanErr != nil {
					cntRows.Close()
					return nil, scanErr
				}
				countsByShareID[shareID] += cnt
			}
			if rowsErr := cntRows.Err(); rowsErr != nil {
				cntRows.Close()
				return nil, rowsErr
			}
			cntRows.Close()
		} else {
			args = append(args, minCutoff)
			ipRows, err := r.db.Reader.QueryContext(
				ctx,
				fmt.Sprintf(`SELECT share_id, last_seen_at FROM profile_share_ips WHERE share_id IN (%s) AND last_seen_at >= ?`, placeholders),
				args...,
			)
			if err != nil {
				return nil, err
			}
			for ipRows.Next() {
				var shareID string
				var lastSeen int64
				if scanErr := ipRows.Scan(&shareID, &lastSeen); scanErr != nil {
					ipRows.Close()
					return nil, scanErr
				}
				if lastSeen >= cutoffs[shareID] {
					countsByShareID[shareID]++
				}
			}
			if rowsErr := ipRows.Err(); rowsErr != nil {
				ipRows.Close()
				return nil, rowsErr
			}
			ipRows.Close()
		}
	}
	for i := range shares {
		shares[i].ActiveIPCount = countsByShareID[shares[i].ID]
		r.overlayShareUsage(&shares[i])
	}
	return shares, nil
}

// ListAllProfileShares exports all profile share records ordered deterministically.
func (r *DataRepo) ListAllProfileShares(ctx context.Context) ([]ProfileShare, error) {
	nowMs := time.Now().UnixMilli()
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT `+profileShareColumns+` FROM profile_shares ORDER BY created_at ASC, id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	shares := make([]ProfileShare, 0)
	for rows.Next() {
		s, err := scanProfileShare(rows, nowMs)
		if err != nil {
			return nil, err
		}
		if _, decErr := r.decryptShare(s); decErr != nil {
			return nil, decErr
		}
		r.overlayShareUsage(s)
		shares = append(shares, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return shares, nil
}

// CountProfileSharesByProfile returns share link counts keyed by profile_id.
func (r *DataRepo) CountProfileSharesByProfile(ctx context.Context) (map[string]int, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT profile_id, COUNT(*) FROM profile_shares GROUP BY profile_id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var pid string
		var cnt int
		if err := rows.Scan(&pid, &cnt); err != nil {
			return nil, err
		}
		counts[pid] = cnt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}

// UpdateProfileShare updates mutable fields of an existing profile share.
func (r *DataRepo) UpdateProfileShare(ctx context.Context, share ProfileShare) (*ProfileShare, error) {
	normalizeShareForWrite(&share)
	if share.UpdatedAt <= 0 {
		share.UpdatedAt = time.Now().UnixMilli()
	}
	encPass, encErr := r.encryptPasscode(share.Passcode)
	if encErr != nil {
		return nil, encErr
	}
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			txCtx,
			`UPDATE profile_shares
			 SET token = ?, share_kind = ?, member_id = ?, remark = ?, display_name = ?, enabled = ?, burn_after_read = ?, max_uses = ?,
			     grace_seconds = ?, expire_mode = ?, expire_duration_sec = ?, expires_at = ?, first_used_at = ?,
			     passcode = ?, locked_target = ?, hide_traffic_info = ?, client_policy = ?, allowed_clients = ?,
			     max_unique_ips = ?, ip_window_hours = ?, fail_action = ?, updated_at = ?
			 WHERE id = ? AND profile_id = ?`,
			share.Token,
			share.ShareKind,
			share.MemberID,
			share.Remark,
			share.DisplayName,
			boolToInt(share.Enabled),
			boolToInt(share.BurnAfterRead),
			share.MaxUses,
			share.GraceSeconds,
			share.ExpireMode,
			share.ExpireDurationSec,
			nullableInt64Ptr(share.ExpiresAt),
			nullableInt64Ptr(share.FirstUsedAt),
			encPass,
			share.LockedTarget,
			boolToInt(share.HideTrafficInfo),
			share.ClientPolicy,
			joinAllowedClients(share.AllowedClients),
			share.MaxUniqueIPs,
			share.IPWindowHours,
			share.FailAction,
			share.UpdatedAt,
			share.ID,
			share.ProfileID,
		)
		return execErr
	})
	if err != nil {
		return nil, err
	}
	updated, found, err := r.GetProfileShareByID(ctx, share.ID)
	if err != nil {
		return nil, err
	}
	if !found {
		return &share, nil
	}
	return updated, nil
}

// RotateProfileShareToken replaces the token for a share belonging to profileID.
func (r *DataRepo) RotateProfileShareToken(ctx context.Context, profileID, shareID, newToken string, nowMs int64) (*ProfileShare, bool, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	var updated bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`UPDATE profile_shares SET token = ?, updated_at = ? WHERE id = ? AND profile_id = ?`,
			strings.TrimSpace(newToken), nowMs, strings.TrimSpace(shareID), strings.TrimSpace(profileID),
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
	latest, found, err := r.GetProfileShareByID(ctx, shareID)
	if err != nil {
		return nil, found, err
	}
	return latest, found, nil
}

// ResetProfileShareUsage clears usage count, first-use activation, IP tracking rows, and resets relative expiry timers.
func (r *DataRepo) ResetProfileShareUsage(ctx context.Context, profileID, shareID string, nowMs int64) (*ProfileShare, bool, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	profileID = strings.TrimSpace(profileID)
	shareID = strings.TrimSpace(shareID)
	var updated bool

	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`SELECT `+profileShareColumns+` FROM profile_shares WHERE id = ? AND profile_id = ? LIMIT 1`,
			shareID, profileID,
		)
		share, scanErr := scanProfileShare(row, nowMs)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
		if _, decErr := r.decryptShare(share); decErr != nil {
			return decErr
		}

		nextExpires := share.ExpiresAt
		switch share.ExpireMode {
		case "after_first_use":
			nextExpires = nil
		case "duration":
			if share.ExpireDurationSec > 0 {
				exp := nowMs + share.ExpireDurationSec*1000
				nextExpires = &exp
			}
		}

		if _, execErr := tx.ExecContext(
			txCtx,
			`UPDATE profile_shares
			 SET used_count = 0, first_used_at = NULL, expires_at = ?, last_used_at = NULL,
			     last_used_ip = '', last_used_ua = '', updated_at = ?
			 WHERE id = ? AND profile_id = ?`,
			nullableInt64Ptr(nextExpires), nowMs, shareID, profileID,
		); execErr != nil {
			return execErr
		}
		if _, execErr := tx.ExecContext(txCtx, `DELETE FROM profile_share_ips WHERE share_id = ?`, shareID); execErr != nil {
			return execErr
		}
		updated = true
		return nil
	})
	if err != nil || !updated {
		return nil, updated, err
	}
	r.clearPendingShareUses(shareID)
	latest, found, err := r.GetProfileShareByID(ctx, shareID)
	if err != nil {
		return nil, found, err
	}
	return latest, found, nil
}

// DeleteProfileShare removes a profile share and its IP tracking rows atomically.
func (r *DataRepo) DeleteProfileShare(ctx context.Context, profileID, shareID string) (bool, error) {
	profileID = strings.TrimSpace(profileID)
	shareID = strings.TrimSpace(shareID)
	var deleted bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`DELETE FROM profile_shares WHERE id = ? AND profile_id = ?`,
			shareID, profileID,
		)
		if execErr != nil {
			return execErr
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deleted = true
		}
		return nil
	})
	if err == nil && deleted {
		r.clearPendingShareUses(shareID)
	}
	return deleted, err
}

// ListProfileShareIPs returns tracked client IPs within the active IP window ordered by last_seen_at descending.
func (r *DataRepo) ListProfileShareIPs(ctx context.Context, shareID string, ipWindowHours, nowMs int64) ([]ProfileShareIPRecord, error) {
	if ipWindowHours <= 0 {
		ipWindowHours = 24
	}
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	cutoff := nowMs - ipWindowHours*3600*1000
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT share_id, ip_key, first_seen_at, last_seen_at, hit_count
		 FROM profile_share_ips
		 WHERE share_id = ? AND last_seen_at >= ?
		 ORDER BY last_seen_at DESC`,
		strings.TrimSpace(shareID), cutoff,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProfileShareIPRecord, 0)
	for rows.Next() {
		var rec ProfileShareIPRecord
		if scanErr := rows.Scan(&rec.ShareID, &rec.IPKey, &rec.FirstSeenAt, &rec.LastSeenAt, &rec.HitCount); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// DeleteProfileShareIP removes a single tracked client IP entry from a share link.
func (r *DataRepo) DeleteProfileShareIP(ctx context.Context, shareID, ipKey string) (bool, error) {
	sid := strings.TrimSpace(shareID)
	ip := strings.TrimSpace(ipKey)
	if sid == "" || ip == "" {
		return false, nil
	}
	var deleted bool
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		res, execErr := tx.ExecContext(
			txCtx,
			`DELETE FROM profile_share_ips WHERE share_id = ? AND ip_key = ?`,
			sid, ip,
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

// BatchProfileSharesAction applies batch disable, delete, or clean_expired operations for a profile's share links.
func (r *DataRepo) BatchProfileSharesAction(ctx context.Context, profileID, action string, ids []string, nowMs int64) (int, []string, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	pid := strings.TrimSpace(profileID)
	act := strings.ToLower(strings.TrimSpace(action))

	var targetIDs []string
	if act == "clean_expired" {
		all, err := r.ListProfileSharesByProfileID(ctx, pid, nowMs)
		if err != nil {
			return 0, nil, err
		}
		for _, item := range all {
			switch item.Status {
			case "expired", "burned", "exhausted":
				targetIDs = append(targetIDs, item.ID)
			}
		}
	} else {
		seen := make(map[string]struct{}, len(ids))
		for _, raw := range ids {
			id := strings.TrimSpace(raw)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			targetIDs = append(targetIDs, id)
		}
	}

	if len(targetIDs) == 0 {
		return 0, []string{}, nil
	}

	var affectedIDs []string
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		for _, chunk := range chunkStrings(targetIDs, defaultSQLInChunkSize) {
			inClause, args := sqlInClause(nil, chunk)
			rows, qErr := tx.QueryContext(
				txCtx,
				fmt.Sprintf(`SELECT id FROM profile_shares WHERE profile_id = ? AND id IN (%s)`, inClause),
				append([]any{pid}, args...)...,
			)
			if qErr != nil {
				return qErr
			}
			var chunkAffected []string
			for rows.Next() {
				var id string
				if sErr := rows.Scan(&id); sErr == nil {
					chunkAffected = append(chunkAffected, id)
				}
			}
			if rErr := rows.Err(); rErr != nil {
				_ = rows.Close()
				return rErr
			}
			_ = rows.Close()
			if len(chunkAffected) == 0 {
				continue
			}
			affectedIDs = append(affectedIDs, chunkAffected...)

			switch act {
			case "disable":
				updArgs := make([]any, 0, 2+len(chunk))
				updArgs = append(updArgs, nowMs, pid)
				updArgs = append(updArgs, args...)
				if _, execErr := tx.ExecContext(
					txCtx,
					fmt.Sprintf(`UPDATE profile_shares SET enabled = 0, updated_at = ? WHERE profile_id = ? AND id IN (%s)`, inClause),
					updArgs...,
				); execErr != nil {
					return execErr
				}
			case "delete", "clean_expired":
				delArgs := append([]any{pid}, args...)
				if _, execErr := tx.ExecContext(
					txCtx,
					fmt.Sprintf(`DELETE FROM profile_shares WHERE profile_id = ? AND id IN (%s)`, inClause),
					delArgs...,
				); execErr != nil {
					return execErr
				}
			default:
				return fmt.Errorf("unsupported batch action: %s", action)
			}
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	if (act == "delete" || act == "clean_expired") && len(affectedIDs) > 0 {
		r.clearPendingShareUses(affectedIDs...)
	}
	return len(affectedIDs), affectedIDs, nil
}

// CheckShareIPWindowAllowed runs a read-only preflight check for whether ipKey is within the active IP window quota.
func (r *DataRepo) CheckShareIPWindowAllowed(ctx context.Context, shareID, ipKey string, maxUniqueIPs, ipWindowHours, nowMs int64) (bool, int, error) {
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
		`SELECT COUNT(*) FROM profile_share_ips WHERE share_id = ? AND last_seen_at >= ?`,
		shareID, cutoff,
	).Scan(&activeCount); err != nil {
		return false, 0, err
	}

	var exists int
	if err := r.db.Reader.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM profile_share_ips WHERE share_id = ? AND ip_key = ? AND last_seen_at >= ?`,
		shareID, ipKey, cutoff,
	).Scan(&exists); err != nil {
		return false, activeCount, err
	}
	if exists > 0 {
		return true, activeCount, nil
	}
	return int64(activeCount) < maxUniqueIPs, activeCount, nil
}

// ConsumeProfileShareUse atomically validates quota, expiry, and IP window inside BEGIN IMMEDIATE and increments usage.
func (r *DataRepo) ConsumeProfileShareUse(ctx context.Context, in ConsumeShareInput) (ConsumeShareResult, error) {
	nowMs := in.NowMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	shareID := strings.TrimSpace(in.ShareID)
	clientIP := strings.TrimSpace(in.ClientIP)
	userAgent := strings.TrimSpace(in.UserAgent)
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}

	var result ConsumeShareResult
	err := r.db.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		row := tx.QueryRowContext(
			txCtx,
			`SELECT `+profileShareColumns+` FROM profile_shares WHERE id = ? LIMIT 1`,
			shareID,
		)
		share, scanErr := scanProfileShare(row, nowMs)
		if errors.Is(scanErr, sql.ErrNoRows) {
			result = ConsumeShareResult{Allowed: false, Reason: "not_found"}
			return nil
		}
		if scanErr != nil {
			return scanErr
		}
		if _, decErr := r.decryptShare(share); decErr != nil {
			return decErr
		}

		if !share.Enabled {
			result = ConsumeShareResult{Allowed: false, Reason: "disabled", Share: share}
			return nil
		}
		if share.ExpiresAt != nil && nowMs >= *share.ExpiresAt {
			result = ConsumeShareResult{Allowed: false, Reason: "expired", Share: share}
			return nil
		}
		effMax := share.EffectiveMaxUses()
		if effMax > 0 && share.UsedCount >= effMax {
			reason := "exhausted"
			if share.BurnAfterRead {
				reason = "burned"
			}
			result = ConsumeShareResult{Allowed: false, Reason: reason, Share: share}
			return nil
		}

		if share.MaxUniqueIPs > 0 && clientIP != "" {
			winHours := share.IPWindowHours
			if winHours <= 0 {
				winHours = 24
			}
			cutoff := nowMs - winHours*3600*1000
			if _, delErr := tx.ExecContext(
				txCtx,
				`DELETE FROM profile_share_ips WHERE share_id = ? AND last_seen_at < ?`,
				shareID, cutoff,
			); delErr != nil {
				return delErr
			}

			var exists int
			if qErr := tx.QueryRowContext(
				txCtx,
				`SELECT COUNT(*) FROM profile_share_ips WHERE share_id = ? AND ip_key = ?`,
				shareID, clientIP,
			).Scan(&exists); qErr != nil {
				return qErr
			}
			if exists == 0 {
				var cnt int
				if cErr := tx.QueryRowContext(
					txCtx,
					`SELECT COUNT(*) FROM profile_share_ips WHERE share_id = ?`,
					shareID,
				).Scan(&cnt); cErr != nil {
					return cErr
				}
				if int64(cnt) >= share.MaxUniqueIPs {
					share.ActiveIPCount = cnt
					result = ConsumeShareResult{Allowed: false, Reason: "ip_limit", Share: share}
					return nil
				}
			}

			if _, upErr := tx.ExecContext(
				txCtx,
				`INSERT INTO profile_share_ips (share_id, ip_key, first_seen_at, last_seen_at, hit_count)
				 VALUES (?, ?, ?, ?, 1)
				 ON CONFLICT(share_id, ip_key) DO UPDATE SET
				   last_seen_at = excluded.last_seen_at,
				   hit_count = hit_count + 1`,
				shareID, clientIP, nowMs, nowMs,
			); upErr != nil {
				return upErr
			}
			var activeCnt int
			if cErr := tx.QueryRowContext(
				txCtx,
				`SELECT COUNT(*) FROM profile_share_ips WHERE share_id = ?`,
				shareID,
			).Scan(&activeCnt); cErr == nil {
				share.ActiveIPCount = activeCnt
			}
		}

		nextFirstUsed := share.FirstUsedAt
		nextExpiresAt := share.ExpiresAt
		if nextFirstUsed == nil {
			ts := nowMs
			nextFirstUsed = &ts
			if share.ExpireMode == "after_first_use" && share.ExpireDurationSec > 0 {
				exp := nowMs + share.ExpireDurationSec*1000
				nextExpiresAt = &exp
			}
		}

		if _, updErr := tx.ExecContext(
			txCtx,
			`UPDATE profile_shares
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
			shareID,
		); updErr != nil {
			return updErr
		}

		share.UsedCount++
		share.FirstUsedAt = nextFirstUsed
		share.ExpiresAt = nextExpiresAt
		lastTs := nowMs
		share.LastUsedAt = &lastTs
		share.LastUsedIP = clientIP
		share.LastUsedUA = userAgent
		share.UpdatedAt = nowMs
		share.Status = ComputeProfileShareStatus(share, nowMs)
		result = ConsumeShareResult{Allowed: true, Share: share}
		return nil
	})
	if err != nil {
		return ConsumeShareResult{}, err
	}
	return result, nil
}

// ReplaceAllProfileSharesInTx clears and replaces all profile shares inside an existing transaction (used by backup restore).
func (r *DataRepo) ReplaceAllProfileSharesInTx(txCtx context.Context, tx *sql.Tx, shares []ProfileShare) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_shares`); err != nil {
		return err
	}
	for _, s := range shares {
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.ProfileID) == "" || strings.TrimSpace(s.Token) == "" {
			continue
		}
		encPass, encErr := r.encryptPasscode(s.Passcode)
		if encErr != nil {
			return encErr
		}
		dbShare := s
		dbShare.Passcode = encPass
		if err := insertProfileShareInTx(txCtx, tx, dbShare); err != nil {
			return err
		}
	}
	return nil
}

// CreateProfileShareInTx inserts a new profile share row inside an existing transaction.
func (r *DataRepo) CreateProfileShareInTx(txCtx context.Context, tx *sql.Tx, share ProfileShare) (ProfileShare, error) {
	nowMs := time.Now().UnixMilli()
	if strings.TrimSpace(share.ID) == "" {
		share.ID = GenerateProfileShareID()
	}
	if strings.TrimSpace(share.Token) == "" {
		share.Token = GenerateProfileShareToken()
	}
	if share.CreatedAt <= 0 {
		share.CreatedAt = nowMs
	}
	if share.UpdatedAt <= 0 {
		share.UpdatedAt = nowMs
	}
	normalizeShareForWrite(&share)
	encPass, encErr := r.encryptPasscode(share.Passcode)
	if encErr != nil {
		return ProfileShare{}, encErr
	}
	dbShare := share
	dbShare.Passcode = encPass
	if err := insertProfileShareInTx(txCtx, tx, dbShare); err != nil {
		return ProfileShare{}, err
	}
	share.Status = ComputeProfileShareStatus(&share, nowMs)
	return share, nil
}

// ListProfileSharesByMemberID returns all shares associated with a given member ID.
func (r *DataRepo) ListProfileSharesByMemberID(ctx context.Context, memberID string) ([]ProfileShare, error) {
	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		return []ProfileShare{}, nil
	}
	nowMs := time.Now().UnixMilli()
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT `+profileShareColumns+` FROM profile_shares WHERE member_id = ? ORDER BY created_at DESC, id DESC`,
		memberID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	shares := make([]ProfileShare, 0)
	for rows.Next() {
		s, err := scanProfileShare(rows, nowMs)
		if err != nil {
			return nil, err
		}
		if _, decErr := r.decryptShare(s); decErr != nil {
			return nil, decErr
		}
		r.overlayShareUsage(s)
		shares = append(shares, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return shares, nil
}

// ListProfileSharesByProfileAndKind returns shares for profileID filtered by share_kind ("temporary" | "member").
func (r *DataRepo) ListProfileSharesByProfileAndKind(ctx context.Context, profileID, kind string) ([]ProfileShare, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return []ProfileShare{}, nil
	}
	kind = normalizeShareKind(kind, "")
	all, err := r.ListProfileSharesByProfileID(ctx, profileID, time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	out := make([]ProfileShare, 0, len(all))
	for _, s := range all {
		if s.ShareKind == kind {
			out = append(out, s)
		}
	}
	return out, nil
}

// DeleteProfileSharesByMemberIDInTx removes all shares (and their tracked IPs) linked to memberID within a transaction.
func (r *DataRepo) DeleteProfileSharesByMemberIDInTx(txCtx context.Context, tx *sql.Tx, memberID string) ([]string, error) {
	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		return nil, nil
	}
	rows, err := tx.QueryContext(txCtx, `SELECT id FROM profile_shares WHERE member_id = ?`, memberID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if scanErr := rows.Scan(&id); scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(ids) == 0 {
		return nil, nil
	}
	if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_shares WHERE member_id = ?`, memberID); err != nil {
		return nil, err
	}
	return ids, nil
}

// ListAllProfileShareIPs exports all tracked share IP window rows ordered deterministically.
func (r *DataRepo) ListAllProfileShareIPs(ctx context.Context) ([]ProfileShareIPRecord, error) {
	rows, err := r.db.Reader.QueryContext(
		ctx,
		`SELECT share_id, ip_key, first_seen_at, last_seen_at, hit_count
		 FROM profile_share_ips ORDER BY share_id ASC, ip_key ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProfileShareIPRecord, 0)
	for rows.Next() {
		var rec ProfileShareIPRecord
		if err := rows.Scan(&rec.ShareID, &rec.IPKey, &rec.FirstSeenAt, &rec.LastSeenAt, &rec.HitCount); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ReplaceAllProfileShareIPsInTx clears and replaces all profile_share_ips rows inside an existing transaction.
func (r *DataRepo) ReplaceAllProfileShareIPsInTx(txCtx context.Context, tx *sql.Tx, records []ProfileShareIPRecord) error {
	if _, err := tx.ExecContext(txCtx, `DELETE FROM profile_share_ips`); err != nil {
		return err
	}
	for _, rec := range records {
		sid := strings.TrimSpace(rec.ShareID)
		ipKey := strings.TrimSpace(rec.IPKey)
		if sid == "" || ipKey == "" {
			continue
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO profile_share_ips (share_id, ip_key, first_seen_at, last_seen_at, hit_count)
			 VALUES (?, ?, ?, ?, ?)`,
			sid, ipKey, rec.FirstSeenAt, rec.LastSeenAt, rec.HitCount,
		); err != nil {
			return err
		}
	}
	return nil
}
