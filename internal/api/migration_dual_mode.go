package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent"
	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/db"
	"github.com/wkwbk/MiHub/internal/repo"
)

// DualModeMigrationSettingKey records idempotent completion metadata in the settings table.
const DualModeMigrationSettingKey = "migration_dual_mode_v2"

// LegacyOwnerCleanupSettingKey marks one-time cleanup/demotion of residual built-in owner users.
const LegacyOwnerCleanupSettingKey = "migration_legacy_owner_v3"

// DualModeMigrationOptions controls MigrateDualModeV2 behavior.
type DualModeMigrationOptions struct {
	// Force re-runs migration even if completion marker already exists (e.g. after restoring a legacy backup).
	Force bool
	// PruneAgentNodes removes legacy agent:* rows from the manual nodes table.
	PruneAgentNodes bool
}

// DualModeMigrationReport summarizes actions taken by MigrateDualModeV2.
type DualModeMigrationReport struct {
	AlreadyApplied            bool     `json:"alreadyApplied"`
	LegacyOwnerCleaned        bool     `json:"legacyOwnerCleaned"`
	LegacyOwnerDemoted        bool     `json:"legacyOwnerDemoted"`
	TelemetryBackfilled       int      `json:"telemetryBackfilled"`
	MigratedBoundProfiles     int      `json:"migratedBoundProfiles"`
	MigratedManualRefProfiles int      `json:"migratedManualRefProfiles"`
	ProfileMembersCreated     int      `json:"profileMembersCreated"`
	DirectUsersPreserved      int      `json:"directUsersPreserved"`
	PrunedAgentNodes          int      `json:"prunedAgentNodes"`
	Warnings                  []string `json:"warnings,omitempty"`
}

func parseAgentNodeIDRef(nodeID string) (inboundID string, userID string, isStandalone bool, ok bool) {
	id := strings.TrimSpace(nodeID)
	if !strings.HasPrefix(id, "agent:") {
		return "", "", false, false
	}
	parts := strings.Split(strings.TrimPrefix(id, "agent:"), ":")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return "", "", false, false
	}
	inboundID = strings.TrimSpace(parts[0])
	if len(parts) == 1 {
		return inboundID, "", true, true
	}
	userID = strings.TrimSpace(parts[1])
	return inboundID, userID, userID == "", true
}

func buildSelfHostedSourceFromLegacyUser(u protocol.UserSpec) protocol.ProfileSelfHostedSource {
	includeClientless := true
	src := protocol.ProfileSelfHostedSource{
		Enabled:            true,
		TagMatchMode:       protocol.TagMatchModeAny,
		SkipOfflineWorkers: true,
		HostOverrideMode:   protocol.HostOverrideModeBoth,
		IncludeClientless:  &includeClientless,
	}
	switch strings.ToLower(strings.TrimSpace(u.InboundScope)) {
	case "all":
		src.Mode = protocol.SelfHostedModeAll
	case "workers":
		src.Mode = protocol.SelfHostedModeSelector
		src.WorkerIDs = append([]string(nil), u.AllowedWorkerIDs...)
	case "protocols":
		src.Mode = protocol.SelfHostedModeSelector
		src.Protocols = append([]string(nil), u.AllowedProtocols...)
	default:
		src.Mode = protocol.SelfHostedModeManual
		src.InboundIDs = append([]string(nil), u.InboundIDs...)
	}
	norm, err := src.Normalized()
	if err != nil {
		return src
	}
	return norm
}

func mergeInboundIDsIntoSource(existing protocol.ProfileSelfHostedSource, inboundIDs []string, includeClientless bool) protocol.ProfileSelfHostedSource {
	out := existing
	out.Enabled = true
	if out.Mode == "" {
		out.Mode = protocol.SelfHostedModeManual
	}
	if out.Mode == protocol.SelfHostedModeManual {
		out.InboundIDs = append(out.InboundIDs, inboundIDs...)
	}
	if includeClientless {
		t := true
		out.IncludeClientless = &t
	}
	norm, err := out.Normalized()
	if err != nil {
		return out
	}
	return norm
}

// MigrateDualModeV2 idempotently migrates legacy agentUserId bindings, manual agent:* node refs,
// immutable TelemetryKey values, one-time cleanup/demotion of residual owner rows, and optional pruning of agent:* rows.
func MigrateDualModeV2(
	ctx context.Context,
	database *db.DB,
	dataRepo *repo.DataRepo,
	settingsRepo *repo.SettingsRepo,
	master *agent.MasterServer,
	opts DualModeMigrationOptions,
) (DualModeMigrationReport, error) {
	var report DualModeMigrationReport
	if database == nil || dataRepo == nil || settingsRepo == nil {
		return report, fmt.Errorf("database, dataRepo and settingsRepo are required")
	}

	if !opts.Force {
		if existing, exists, err := settingsRepo.GetRaw(ctx, DualModeMigrationSettingKey); err != nil {
			return report, fmt.Errorf("check dual-mode migration marker: %w", err)
		} else if exists && strings.TrimSpace(existing) != "" {
			report.AlreadyApplied = true
			return report, nil
		}
	}

	profiles, err := dataRepo.ListProfiles(ctx)
	if err != nil {
		return report, fmt.Errorf("list profiles: %w", err)
	}

	usersByID := make(map[string]protocol.UserSpec)
	if master != nil {
		for _, u := range master.ListUserSnapshots() {
			usersByID[u.ID] = u
		}
	}

	nowMs := time.Now().UnixMilli()
	nowISO := time.Now().UTC().Format(time.RFC3339Nano)
	profileBoundUserIDs := make(map[string]struct{})
	if existingMembers, mErr := dataRepo.ListAllProfileMembers(ctx); mErr == nil {
		for _, pm := range existingMembers {
			if mid := strings.TrimSpace(pm.MemberID); mid != "" {
				profileBoundUserIDs[mid] = struct{}{}
			}
		}
	}
	if existingShares, sErr := dataRepo.ListAllProfileShares(ctx); sErr == nil {
		for _, sh := range existingShares {
			if mid := strings.TrimSpace(sh.MemberID); mid != "" {
				profileBoundUserIDs[mid] = struct{}{}
			}
		}
	}
	updatedProfiles := make([]map[string]any, 0)
	memberRecords := make([]repo.ProfileMemberRecord, 0)

	for _, rawProfile := range profiles {
		if rawProfile == nil {
			continue
		}
		pid := strings.TrimSpace(strVal(rawProfile, "id"))
		if pid == "" {
			continue
		}
		cp := cloneMap(rawProfile)
		changed := false

		// Parse any pre-existing selfHostedSource.
		var shSource protocol.ProfileSelfHostedSource
		hasExistingSH := false
		if rawSH, ok := cp["selfHostedSource"]; ok && rawSH != nil {
			if parsed, present, parseErr := protocol.ParseProfileSelfHostedSource(rawSH); parseErr == nil && present {
				shSource = parsed
				hasExistingSH = true
			}
		}

		// Scenario A: legacy dedicated profile bound to agentUserId.
		boundUID := strings.TrimSpace(strVal(cp, "agentUserId"))
		if boundUID != "" {
			if u, exists := usersByID[boundUID]; exists {
				if !hasExistingSH || !shSource.Enabled {
					shSource = buildSelfHostedSourceFromLegacyUser(u)
					hasExistingSH = true
				}
				cp["selfHostedSource"] = shSource.ToMap()
				cp["legacyBoundMemberId"] = u.ID
				profileBoundUserIDs[u.ID] = struct{}{}
				memberRecords = append(memberRecords, repo.ProfileMemberRecord{
					ProfileID: pid,
					MemberID:  u.ID,
					CreatedAt: nowMs,
					UpdatedAt: nowMs,
				})
				report.MigratedBoundProfiles++
				changed = true
			} else {
				report.Warnings = append(report.Warnings, fmt.Sprintf("profile %q referenced missing agentUserId %q", pid, boundUID))
			}
		}

		// Scenario B: profile manually selected agent:* nodes in manualNodes.
		if rawManualRefs, ok := cp["manualNodes"].([]any); ok && len(rawManualRefs) > 0 {
			remainingManual := make([]any, 0, len(rawManualRefs))
			extractedInbounds := make([]string, 0)
			refUsers := make(map[string]struct{})
			hasStandalone := false
			hadAgentRefs := false

			for _, item := range rawManualRefs {
				nid := strings.TrimSpace(fmt.Sprint(item))
				ibID, uid, standalone, isAgentRef := parseAgentNodeIDRef(nid)
				if !isAgentRef {
					remainingManual = append(remainingManual, item)
					continue
				}
				hadAgentRefs = true
				if ibID != "" {
					extractedInbounds = append(extractedInbounds, ibID)
				}
				if standalone {
					hasStandalone = true
				} else if uid != "" {
					refUsers[uid] = struct{}{}
				}
			}

			if hadAgentRefs {
				cp["manualNodes"] = remainingManual
				if len(extractedInbounds) > 0 {
					if !hasExistingSH {
						includeCL := true
						shSource = protocol.ProfileSelfHostedSource{
							Enabled:            true,
							Mode:               protocol.SelfHostedModeManual,
							TagMatchMode:       protocol.TagMatchModeAny,
							SkipOfflineWorkers: true,
							HostOverrideMode:   protocol.HostOverrideModeBoth,
							IncludeClientless:  &includeCL,
						}
						hasExistingSH = true
					}
					shSource = mergeInboundIDsIntoSource(shSource, extractedInbounds, hasStandalone)
					cp["selfHostedSource"] = shSource.ToMap()
				}

				// Preserve single-user credential continuity when an unbound profile only referenced one valid agent user.
				if boundUID == "" && len(refUsers) == 1 {
					for onlyUID := range refUsers {
						if u, exists := usersByID[onlyUID]; exists {
							cp["legacyBoundMemberId"] = u.ID
							profileBoundUserIDs[u.ID] = struct{}{}
							memberRecords = append(memberRecords, repo.ProfileMemberRecord{
								ProfileID: pid,
								MemberID:  u.ID,
								CreatedAt: nowMs,
								UpdatedAt: nowMs,
							})
						}
					}
				} else if boundUID == "" && len(refUsers) > 1 {
					report.Warnings = append(
						report.Warnings,
						fmt.Sprintf("profile %q referenced agent nodes from %d distinct users; skipped automatic single-user legacy binding", pid, len(refUsers)),
					)
				}

				report.MigratedManualRefProfiles++
				changed = true
			}
		}

		if changed {
			cp["updatedAt"] = nowISO
			var cfgVer int64 = 1
			if cv, ok := repo.ToInt64(cp["configVersion"]); ok && cv >= 1 {
				cfgVer = cv + 1
			}
			cp["configVersion"] = cfgVer
			updatedProfiles = append(updatedProfiles, cp)
		}
	}

	// Step 1: Persist MasterServer user updates first so any legacy sync hooks run BEFORE pruning nodes.
	if master != nil {
		uRes, err := master.ApplyDualModeUserMigration(ctx, profileBoundUserIDs)
		if err != nil {
			return report, fmt.Errorf("apply dual-mode user migration: %w", err)
		}
		report.LegacyOwnerCleaned = uRes.LegacyOwnerCleaned
		report.LegacyOwnerDemoted = uRes.LegacyOwnerDemoted
		report.TelemetryBackfilled = uRes.TelemetryBackfilled
		report.DirectUsersPreserved = uRes.DirectPreserved
	}

	// Step 2: Atomically commit profile updates, profile_members bindings, optional agent:* pruning, and marker.
	err = database.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if len(updatedProfiles) > 0 {
			if err := dataRepo.PutManyProfilesInTx(txCtx, tx, updatedProfiles); err != nil {
				return fmt.Errorf("persist migrated profiles: %w", err)
			}
		}
		for _, rec := range memberRecords {
			if err := dataRepo.UpsertProfileMemberInTx(txCtx, tx, rec); err != nil {
				return fmt.Errorf("upsert migrated profile member (%s, %s): %w", rec.ProfileID, rec.MemberID, err)
			}
			report.ProfileMembersCreated++
		}
		if opts.PruneAgentNodes {
			res, err := tx.ExecContext(
				txCtx,
				`DELETE FROM nodes WHERE id LIKE 'agent:%' OR LOWER(COALESCE(json_extract(data, '$.source'), '')) = 'agent'`,
			)
			if err != nil {
				return fmt.Errorf("prune legacy agent nodes: %w", err)
			}
			if n, _ := res.RowsAffected(); n > 0 {
				report.PrunedAgentNodes = int(n)
			}
		}

		markerBytes, err := json.Marshal(map[string]any{
			"version":                   2,
			"appliedAt":                 nowISO,
			"legacyOwnerCleaned":        report.LegacyOwnerCleaned,
			"legacyOwnerDemoted":        report.LegacyOwnerDemoted,
			"prunedAgentNodes":          report.PrunedAgentNodes,
			"migratedBoundProfiles":     report.MigratedBoundProfiles,
			"migratedManualRefProfiles": report.MigratedManualRefProfiles,
			"profileMembersCreated":     report.ProfileMembersCreated,
			"directUsersPreserved":      report.DirectUsersPreserved,
			"warnings":                  report.Warnings,
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO settings (key, value, config_version, updated_at)
			 VALUES (?, ?, 1, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET
			     value = excluded.value,
			     config_version = settings.config_version + 1,
			     updated_at = CURRENT_TIMESTAMP`,
			DualModeMigrationSettingKey,
			string(markerBytes),
		); err != nil {
			return fmt.Errorf("write dual-mode migration marker: %w", err)
		}
		if _, err := tx.ExecContext(
			txCtx,
			`INSERT INTO settings (key, value, config_version, updated_at)
			 VALUES (?, ?, 1, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET
			     value = excluded.value,
			     config_version = settings.config_version + 1,
			     updated_at = CURRENT_TIMESTAMP`,
			LegacyOwnerCleanupSettingKey,
			"done",
		); err != nil {
			return fmt.Errorf("write legacy owner cleanup marker: %w", err)
		}
		return nil
	})
	if err != nil {
		return report, err
	}
	return report, nil
}

// RunStartupDualModeMigration runs MigrateDualModeV2 once at Master startup.
// When legacy data exists prior to migration, it creates a standalone SQLite snapshot
// (`mihub_pre_dualmode_backup.db`) via VACUUM INTO before pruning legacy `agent:*` rows.
func RunStartupDualModeMigration(
	ctx context.Context,
	dataDir string,
	database *db.DB,
	dataRepo *repo.DataRepo,
	settingsRepo *repo.SettingsRepo,
	master *agent.MasterServer,
) (DualModeMigrationReport, error) {
	if database == nil || dataRepo == nil || settingsRepo == nil {
		return DualModeMigrationReport{}, fmt.Errorf("database, dataRepo and settingsRepo are required")
	}
	if existing, exists, err := settingsRepo.GetRaw(ctx, DualModeMigrationSettingKey); err != nil {
		return DualModeMigrationReport{}, err
	} else if exists && strings.TrimSpace(existing) != "" {
		report := DualModeMigrationReport{AlreadyApplied: true}
		if cleanupDone, cleanupExists, cErr := settingsRepo.GetRaw(ctx, LegacyOwnerCleanupSettingKey); cErr == nil && (!cleanupExists || strings.TrimSpace(cleanupDone) == "") {
			if master != nil {
				cleaned, demoted, _ := master.CleanupLegacyOwnerUser(ctx, func(userID string) bool {
					if binds, err := dataRepo.ListProfileMembersByMemberID(ctx, userID); err == nil && len(binds) > 0 {
						return true
					}
					if shares, err := dataRepo.ListProfileSharesByMemberID(ctx, userID); err == nil && len(shares) > 0 {
						return true
					}
					if hist, err := dataRepo.QueryMemberTrafficHistory(ctx, userID, ""); err == nil && len(hist) > 0 {
						return true
					}
					return false
				})
				report.LegacyOwnerCleaned = cleaned
				report.LegacyOwnerDemoted = demoted
			}
			_ = settingsRepo.PutJSON(ctx, LegacyOwnerCleanupSettingKey, map[string]any{
				"done":    true,
				"cleaned": report.LegacyOwnerCleaned,
				"demoted": report.LegacyOwnerDemoted,
				"at":      time.Now().UTC().Format(time.RFC3339Nano),
			})
		}
		return report, nil
	}

	// Check whether legacy data exists before taking a pre-migration backup snapshot.
	hasLegacyData := false
	if profiles, err := dataRepo.ListProfiles(ctx); err == nil && len(profiles) > 0 {
		hasLegacyData = true
	}
	if !hasLegacyData {
		if nodes, err := dataRepo.ListRemoteManualNodes(ctx); err == nil && len(nodes) > 0 {
			hasLegacyData = true
		}
	}
	if !hasLegacyData && master != nil && len(master.ListUserSnapshots()) > 0 {
		hasLegacyData = true
	}
	if hasLegacyData && strings.TrimSpace(dataDir) != "" {
		backupPath := filepath.Join(strings.TrimSpace(dataDir), "mihub_pre_dualmode_backup.db")
		if err := database.BackupTo(ctx, backupPath); err != nil {
			return DualModeMigrationReport{}, fmt.Errorf("create pre-dualmode SQLite backup %q: %w", backupPath, err)
		}
	}

	return MigrateDualModeV2(ctx, database, dataRepo, settingsRepo, master, DualModeMigrationOptions{
		PruneAgentNodes: true,
	})
}
