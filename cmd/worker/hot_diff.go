package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

func jsonValueEqual(a, b any) bool {
	switch av := a.(type) {
	case nil:
		return b == nil
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case float64:
		bv, ok := b.(float64)
		return ok && av == bv
	case int:
		bv, ok := b.(int)
		return ok && av == bv
	case int64:
		bv, ok := b.(int64)
		return ok && av == bv
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !jsonValueEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			ov, exists := bv[k]
			if !exists || !jsonValueEqual(v, ov) {
				return false
			}
		}
		return true
	case []string:
		bv, ok := b.([]string)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if av[i] != bv[i] {
				return false
			}
		}
		return true
	case map[string]string:
		bv, ok := b.(map[string]string)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			if ov, exists := bv[k]; !exists || v != ov {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// XrayClientDiffOp describes a single incremental user mutation against Xray HandlerService.
type XrayClientDiffOp struct {
	Action   string // "remove" | "add"
	Tag      string
	Protocol string
	Email    string
	Client   map[string]any
}

// ComputeXrayClientDiff compares oldJSON and newJSON. If everything except active clients inside
// existing non-API inbounds is structurally identical, it returns canHotDiff=true plus minimal remove/add ops.
func ComputeXrayClientDiff(oldJSON, newJSON string) ([]XrayClientDiffOp, bool) {
	var oldDoc, newDoc map[string]any
	if err := json.Unmarshal([]byte(oldJSON), &oldDoc); err != nil {
		return nil, false
	}
	if err := json.Unmarshal([]byte(newJSON), &newDoc); err != nil {
		return nil, false
	}

	oldInbounds, oldClients, okOld := extractAndStripInboundClients(oldDoc)
	newInbounds, newClients, okNew := extractAndStripInboundClients(newDoc)
	if !okOld || !okNew {
		return nil, false
	}
	if len(oldInbounds) != len(newInbounds) || !jsonValueEqual(oldDoc, newDoc) {
		return nil, false
	}

	// Ensure all non-API inbound protocols support `xray api rmu/adu` hot mutation cleanly
	for _, meta := range newInbounds {
		if meta.tag == "api" {
			continue
		}
		switch meta.proto {
		case "vless", "vmess", "trojan", "shadowsocks":
		default:
			return nil, false
		}
	}

	var ops []XrayClientDiffOp
	for _, meta := range newInbounds {
		if meta.tag == "api" {
			continue
		}
		oldByEmail := oldClients[meta.tag]
		newByEmail := newClients[meta.tag]

		for email, oldClient := range oldByEmail {
			newClient, exists := newByEmail[email]
			if !exists {
				ops = append(ops, XrayClientDiffOp{
					Action:   "remove",
					Tag:      meta.tag,
					Protocol: meta.proto,
					Email:    email,
				})
				continue
			}
			if !jsonValueEqual(oldClient, newClient) {
				ops = append(ops,
					XrayClientDiffOp{
						Action:   "remove",
						Tag:      meta.tag,
						Protocol: meta.proto,
						Email:    email,
					},
					XrayClientDiffOp{
						Action:   "add",
						Tag:      meta.tag,
						Protocol: meta.proto,
						Email:    email,
						Client:   newClient,
					},
				)
			}
		}
		for email, newClient := range newByEmail {
			if _, existed := oldByEmail[email]; !existed {
				ops = append(ops, XrayClientDiffOp{
					Action:   "add",
					Tag:      meta.tag,
					Protocol: meta.proto,
					Email:    email,
					Client:   newClient,
				})
			}
		}
	}
	return ops, true
}

type inboundMeta struct {
	tag   string
	proto string
}

func extractAndStripInboundClients(doc map[string]any) ([]inboundMeta, map[string]map[string]map[string]any, bool) {
	rawList, ok := doc["inbounds"].([]any)
	if !ok {
		return nil, nil, false
	}
	metas := make([]inboundMeta, 0, len(rawList))
	clientsByTag := make(map[string]map[string]map[string]any)

	for _, item := range rawList {
		ib, ok := item.(map[string]any)
		if !ok {
			return nil, nil, false
		}
		tag, _ := ib["tag"].(string)
		proto, _ := ib["protocol"].(string)
		if tag == "" {
			return nil, nil, false
		}
		metas = append(metas, inboundMeta{tag: tag, proto: strings.ToLower(proto)})
		if tag == "api" {
			continue
		}

		settings, ok := ib["settings"].(map[string]any)
		if !ok {
			return nil, nil, false
		}
		byEmail := make(map[string]map[string]any)
		if rawClients, exists := settings["clients"]; exists {
			clientSlice, ok := rawClients.([]any)
			if !ok {
				return nil, nil, false
			}
			for _, rc := range clientSlice {
				cm, ok := rc.(map[string]any)
				if !ok {
					return nil, nil, false
				}
				email, _ := cm["email"].(string)
				email = strings.TrimSpace(email)
				if email == "" {
					return nil, nil, false
				}
				if _, dup := byEmail[email]; dup {
					return nil, nil, false
				}
				byEmail[email] = cm
			}
			delete(settings, "clients")
		}
		clientsByTag[tag] = byEmail
	}
	return metas, clientsByTag, true
}

func (s *XraySupervisor) applyHotDiff(binPath string, ops []XrayClientDiffOp) error {
	if s.hotDiffFn != nil {
		return s.hotDiffFn(binPath, s.xrayAPI, ops)
	}
	apiAddr := strings.TrimSpace(s.xrayAPI)
	if apiAddr == "" {
		apiAddr = "127.0.0.1:10085"
	}

	for _, op := range ops {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		switch op.Action {
		case "remove":
			cmd := s.newCommand(ctx, binPath, "api", "rmu", "--server="+apiAddr, "-tag", op.Tag, op.Email)
			out, err := cmd.CombinedOutput()
			cancel()
			if err != nil {
				return fmt.Errorf("xray api rmu (%s/%s): %w (%s)", op.Tag, op.Email, err, trimCmdOutput(out))
			}
		case "add":
			payload, err := json.Marshal(map[string]any{
				"inbounds": []map[string]any{
					{
						"tag":      op.Tag,
						"protocol": op.Protocol,
						"settings": map[string]any{
							"clients": []map[string]any{op.Client},
						},
					},
				},
			})
			if err != nil {
				cancel()
				return err
			}
			tmp, err := os.CreateTemp("", "mihub-adu-*.json")
			if err != nil {
				cancel()
				return err
			}
			tmpPath := tmp.Name()
			_, wErr := tmp.Write(payload)
			cErr := tmp.Close()
			if wErr != nil || cErr != nil {
				_ = os.Remove(tmpPath)
				cancel()
				return fmt.Errorf("write adu temp json: %v / %v", wErr, cErr)
			}
			cmd := s.newCommand(ctx, binPath, "api", "adu", "--server="+apiAddr, tmpPath)
			out, err := cmd.CombinedOutput()
			_ = os.Remove(tmpPath)
			cancel()
			if err != nil {
				return fmt.Errorf("xray api adu (%s/%s): %w (%s)", op.Tag, op.Email, err, trimCmdOutput(out))
			}
		default:
			cancel()
			return fmt.Errorf("unknown hot diff action %q", op.Action)
		}
	}
	return nil
}
