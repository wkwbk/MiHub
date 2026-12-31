package agent

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/secrets"
)

func encodeWorkerForDB(wk *protocol.WorkerInfo, kr *secrets.Keyring) (canonicalJSON, dbJSON string, err error) {
	if wk == nil {
		return "", "", nil
	}
	canonicalWk := *wk
	canonicalWk.WSConnected = false
	canonicalRaw, err := json.Marshal(&canonicalWk)
	if err != nil {
		return "", "", err
	}
	canonicalJSON = string(canonicalRaw)
	dbJSON = canonicalJSON
	if kr != nil && canonicalWk.Token != "" {
		encTok, changed, encErr := kr.EnsureEncrypted(canonicalWk.Token)
		if encErr != nil {
			return "", "", encErr
		}
		if changed {
			dbWk := canonicalWk
			dbWk.Token = encTok
			dbRaw, marshalErr := json.Marshal(&dbWk)
			if marshalErr != nil {
				return "", "", marshalErr
			}
			dbJSON = string(dbRaw)
		}
	}
	return canonicalJSON, dbJSON, nil
}

func decodeWorkerFromDB(id string, raw []byte, kr *secrets.Keyring, hasWS bool) (protocol.WorkerInfo, string, error) {
	var item protocol.WorkerInfo
	if err := json.Unmarshal(raw, &item); err != nil {
		return item, "", err
	}
	if kr != nil && item.Token != "" {
		decTok, decErr := kr.DecryptString(item.Token)
		if decErr != nil {
			return item, "", fmt.Errorf("decrypt worker %q token: %w", id, decErr)
		}
		item.Token = decTok
	}
	canonicalItem := item
	canonicalItem.WSConnected = false
	canonicalRaw, err := json.Marshal(&canonicalItem)
	if err != nil {
		return item, "", err
	}
	item.WSConnected = hasWS
	return item, string(canonicalRaw), nil
}

func encodeInboundRow(ib *protocol.InboundSpec) (inboundFlushItem, error) {
	if ib == nil {
		return inboundFlushItem{}, nil
	}
	raw, err := json.Marshal(ib)
	if err != nil {
		return inboundFlushItem{}, err
	}
	return inboundFlushItem{
		id:       ib.ID,
		workerID: ib.WorkerID,
		protocol: ib.Protocol,
		port:     ib.Port,
		enabled:  boolToInt(ib.Enabled),
		tag:      ib.Tag,
		up:       ib.Up,
		down:     ib.Down,
		data:     string(raw),
	}, nil
}

func encodeUserRow(u *protocol.UserSpec) (userFlushItem, error) {
	if u == nil {
		return userFlushItem{}, nil
	}
	cp := *u
	cp.Scope = protocol.NormalizeInboundScope(u.Scope)
	cp.Tags = protocol.NormalizeTags(u.Tags)
	raw, err := json.Marshal(&cp)
	if err != nil {
		return userFlushItem{}, err
	}
	return userFlushItem{
		id:         u.ID,
		enabled:    boolToInt(u.Enable),
		email:      u.Email,
		expiryTime: u.ExpiryTime,
		totalBytes: u.TotalGB,
		up:         u.Up,
		down:       u.Down,
		data:       string(raw),
	}, nil
}

func digestInboundRow(workerID, proto string, port, enabled int, tag string, up, down int64, data string) string {
	return digestString(
		workerID, proto, strconv.Itoa(port), strconv.Itoa(enabled),
		tag, strconv.FormatInt(up, 10), strconv.FormatInt(down, 10), data,
	)
}

func digestUserRow(enabled int, email string, expiryTime, totalBytes, up, down int64, data string) string {
	return digestString(
		strconv.Itoa(enabled), email, strconv.FormatInt(expiryTime, 10),
		strconv.FormatInt(totalBytes, 10), strconv.FormatInt(up, 10), strconv.FormatInt(down, 10),
		data,
	)
}
