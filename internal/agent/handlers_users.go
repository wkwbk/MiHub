package agent

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/agent/xraycfg"
)

func normalizeUserSpec(
	req protocol.UpsertUserRequest,
	existing *protocol.UserSpec,
	allUsers map[string]*protocol.UserSpec,
) (*protocol.UserSpec, error) {
	rawKind := strings.TrimSpace(req.Kind)
	if rawKind == "" && existing != nil {
		rawKind = existing.Kind
	}
	kind := protocol.NormalizeUserKind(rawKind)

	var id, createdAt string
	if existing != nil {
		id = existing.ID
		createdAt = existing.CreatedAt
	} else {
		rawID, err := xraycfg.GenerateUUIDv4()
		if err != nil {
			return nil, err
		}
		switch kind {
		case protocol.UserKindTemporary:
			id = "tmp-" + rawID[:8]
		case protocol.UserKindPublic:
			id = "pub-" + rawID[:8]
		default:
			id = "usr-" + rawID[:8]
		}
		createdAt = time.Now().UTC().Format(time.RFC3339)
	}

	email := strings.TrimSpace(req.Email)
	if email == "" && existing != nil {
		email = existing.Email
	}
	if email == "" {
		switch kind {
		case protocol.UserKindTemporary:
			email = "临时分享-" + strings.TrimPrefix(id, "tmp-")
		case protocol.UserKindPublic:
			email = "公开订阅-" + strings.TrimPrefix(id, "pub-")
		default:
			return nil, fmt.Errorf("用户 Email / 名称不能为空")
		}
	}
	if kind == protocol.UserKindStandard {
		for _, other := range allUsers {
			if other == nil || protocol.NormalizeUserKind(other.Kind) != protocol.UserKindStandard {
				continue
			}
			if existing != nil && other.ID == existing.ID {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(other.Email), email) {
				return nil, fmt.Errorf("用户 Email %q 已存在", email)
			}
		}
	}

	if req.ResetDay < 0 || req.ResetDay > 28 {
		return nil, fmt.Errorf("resetDay must be between 0 and 28")
	}
	maxOnlineIPs := req.MaxOnlineIPs
	if maxOnlineIPs < 0 {
		maxOnlineIPs = 0
	}
	maxIPAction := strings.ToLower(strings.TrimSpace(req.MaxIPAction))
	if maxIPAction == "" && existing != nil {
		maxIPAction = strings.ToLower(strings.TrimSpace(existing.MaxIPAction))
	}
	switch maxIPAction {
	case "", "alert":
		maxIPAction = "alert"
	case "disable":
	default:
		return nil, fmt.Errorf("invalid maxIpAction %q (use alert or disable)", req.MaxIPAction)
	}

	var uuidVal, passVal string
	if kind != protocol.UserKindPublic {
		uuidVal = strings.TrimSpace(req.UUID)
		if uuidVal == "" && existing != nil {
			uuidVal = existing.UUID
		}
		if uuidVal == "" {
			u, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return nil, err
			}
			uuidVal = u
		}

		passVal = strings.TrimSpace(req.Password)
		if passVal == "" && existing != nil {
			passVal = existing.Password
		}
		if passVal == "" {
			p, err := xraycfg.GenerateUUIDv4()
			if err != nil {
				return nil, err
			}
			passVal = p
		}
	}

	enable := true
	if req.Enable != nil {
		enable = *req.Enable
	} else if existing != nil {
		enable = existing.Enable
	}

	var up, down, lastResetAt int64
	var quotaDisabled bool
	var telemetryKey string
	if existing != nil {
		up = existing.Up
		down = existing.Down
		lastResetAt = existing.LastResetAt
		telemetryKey = strings.TrimSpace(existing.TelemetryKey)
		if telemetryKey == "" {
			telemetryKey = existing.ID
		}
		if !enable {
			quotaDisabled = existing.QuotaDisabled
		}
	} else {
		telemetryKey = id
	}
	if req.ResetDay > 0 && lastResetAt == 0 {
		lastResetAt = time.Now().UnixMilli()
	}

	return &protocol.UserSpec{
		ID:            id,
		TelemetryKey:  telemetryKey,
		Kind:          kind,
		Email:         email,
		Note:          strings.TrimSpace(req.Note),
		UUID:          uuidVal,
		Password:      passVal,
		Flow:          strings.TrimSpace(req.Flow),
		Enable:        enable,
		ExpiryTime:    req.ExpiryTime,
		TotalGB:       req.TotalGB,
		ResetDay:      req.ResetDay,
		LastResetAt:   lastResetAt,
		QuotaDisabled: quotaDisabled,
		MaxOnlineIPs:  maxOnlineIPs,
		MaxIPAction:   maxIPAction,
		Up:            up,
		Down:          down,
		CreatedAt:     createdAt,
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *MasterServer) affectedWorkersForInboundsLocked(lists ...[]string) map[string]struct{} {
	workers := make(map[string]struct{})
	for _, list := range lists {
		for _, ibID := range list {
			if ib := s.state.Inbounds[ibID]; ib != nil && strings.TrimSpace(ib.WorkerID) != "" {
				workers[ib.WorkerID] = struct{}{}
			}
		}
	}
	return workers
}

func (s *MasterServer) bumpWorkersLocked(workerIDs map[string]struct{}, nowMs int64) {
	for wkID := range workerIDs {
		s.invalidateWorkerConfigLocked(wkID)
		s.activeSnapshot[wkID] = s.workerActiveSignatureLocked(wkID, nowMs)
	}
}

func (s *MasterServer) materializedInboundsListLocked(now time.Time, lists ...[]string) []protocol.InboundSpec {
	seen := make(map[string]bool)
	out := make([]protocol.InboundSpec, 0)
	for _, list := range lists {
		for _, ibID := range list {
			if ibID == "" || seen[ibID] {
				continue
			}
			seen[ibID] = true
			if ib := s.state.Inbounds[ibID]; ib != nil && !isInternalRelayInbound(ib) {
				out = append(out, s.materializeInboundLocked(ib, now))
			}
		}
	}
	return out
}

func (s *MasterServer) handleUsers(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	now := time.Now()
	s.mu.RLock()
	list := make([]protocol.UserSpec, 0, len(s.state.Users))
	for _, u := range s.state.Users {
		if u != nil {
			list = append(list, s.hydrateUserLocked(u, now))
		}
	}
	s.mu.RUnlock()
	slices.SortFunc(list, func(a, b protocol.UserSpec) int {
		if c := cmp.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(a.Email), strings.ToLower(b.Email))
	})
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "users": list})
}
