package api_test

import (
	"encoding/base64"
	"github.com/wkwbk/MiHub/internal/api"
	"github.com/wkwbk/MiHub/internal/netutil"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestProfileFollowGlobalPrefixSettings(t *testing.T) {
	inst := startBatch2App(t)
	base := inst.BaseURL()
	inst.Router().ConfigureTestNetwork(api.NetworkTestConfig{Outbound: netutil.OutboundPolicy{AllowPrivate: true}})

	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawNodes := "vless://11111111-1111-1111-1111-111111111111@8.8.8.8:443?security=tls&type=tcp#HK-Node1"
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(rawNodes))))
	}))
	defer upstreamSrv.Close()

	// Disable global manual node prefix, subscription prefix, and flag emoji.
	code, _ := doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"profileToken":    "mysub",
		"enableFlagEmoji": false,
		"defaultPrefixSettings": map[string]any{
			"enableManualNodes":   false,
			"enableSubscriptions": false,
			"manualNodePrefix":    "手动节点",
			"prependTagName":      false,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("settings patch failed: %d", code)
	}

	code, subRes := doAdminJSON(t, base, http.MethodPost, "/api/subscriptions", map[string]any{
		"name": "MockAirport",
		"url":  upstreamSrv.URL + "/sub",
		"tags": []string{"高速", "备用"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create sub failed: %d %+v", code, subRes)
	}
	subID := subRes["data"].(map[string]any)["id"].(string)

	code, nodeRes := doAdminJSON(t, base, http.MethodPost, "/api/nodes", map[string]any{
		"name": "SG-Direct",
		"url":  "trojan://pass123@1.1.1.1:443#SG-Direct",
		"tags": []string{"家宽", "直连"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create manual node failed: %d %+v", code, nodeRes)
	}
	nodeID := nodeRes["data"].(map[string]any)["id"].(string)

	// Profile saved with "follow global" nulls/empty string and empty operators array,
	// matching ProfileModal.vue output.
	code, profRes := doAdminJSON(t, base, http.MethodPost, "/api/profiles", map[string]any{
		"name":          "NoPrefixProfile",
		"enabled":       true,
		"subscriptions": []string{subID},
		"manualNodes":   []string{nodeID},
		"operators":     []any{},
		"prefixSettings": map[string]any{
			"enableManualNodes":   nil,
			"enableSubscriptions": nil,
			"manualNodePrefix":    "",
			"prependTagName":      nil,
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create profile failed: %d %+v", code, profRes)
	}
	profID := profRes["data"].(map[string]any)["id"].(string)

	code, uRes := doAdminJSON(t, base, http.MethodPost, "/api/sub-users", map[string]any{
		"name":   "NoPrefixUser",
		"kind":   "standard",
		"token":  "noprefix",
		"planId": profID,
	})
	if code != http.StatusCreated {
		t.Fatalf("create user failed: %d %+v", code, uRes)
	}

	fetchDecodedSub := func() string {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, base+"/mysub/noprefix?b64=1", nil)
		if err != nil {
			t.Fatalf("new req: %v", err)
		}
		req.Header.Set("User-Agent", "v2rayN/6.0")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("get sub: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 sub, got %d: %s", resp.StatusCode, string(body))
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(body)))
		if err != nil {
			t.Fatalf("decode base64: %v (raw=%q)", err, string(body))
		}
		unescaped, err := url.QueryUnescape(string(decoded))
		if err != nil {
			return string(decoded)
		}
		return unescaped
	}

	// 1. Follow global (disabled) => neither manual node nor subscription should be prefixed.
	decoded := fetchDecodedSub()
	if strings.Contains(decoded, "手动节点") {
		t.Fatalf("manual node unexpectedly prefixed when global enableManualNodes=false: %s", decoded)
	}
	if strings.Contains(decoded, "MockAirport") {
		t.Fatalf("subscription node unexpectedly prefixed when global enableSubscriptions=false: %s", decoded)
	}
	if !strings.Contains(decoded, "#SG-Direct") || !strings.Contains(decoded, "#HK-Node1") {
		t.Fatalf("expected original node names preserved, got: %s", decoded)
	}

	// 2. Profile explicitly enables manual node prefix with custom text + prependTagName => overrides global.
	code, updRes := doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profID, map[string]any{
		"prefixSettings": map[string]any{
			"enableManualNodes":   true,
			"enableSubscriptions": nil,
			"manualNodePrefix":    "自建",
			"prependTagName":      true,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("update profile failed: %d %+v", code, updRes)
	}

	decoded = fetchDecodedSub()
	if !strings.Contains(decoded, "#家宽 - 自建 - SG-Direct") {
		t.Fatalf("expected manual node to have first tag + custom prefix, got: %s", decoded)
	}
	if !strings.Contains(decoded, "#高速 - HK-Node1") {
		t.Fatalf("expected subscription node to have first tag without sub name, got: %s", decoded)
	}
	if strings.Contains(decoded, "MockAirport") {
		t.Fatalf("subscription prefix should still follow global false, got: %s", decoded)
	}

	// 3. Global defaultOperators applies when profile.operators is empty ([]),
	//    and is overridden when profile defines its own non-empty operators.
	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/settings", map[string]any{
		"defaultOperators": []map[string]any{
			{
				"type":    "rename",
				"enabled": true,
				"params": map[string]any{
					"regex": map[string]any{
						"enabled": true,
						"rules": []map[string]any{
							{"pattern": "^(.*)$", "replacement": "GLOBAL-$1"},
						},
					},
				},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("settings defaultOperators patch failed: %d", code)
	}

	decoded = fetchDecodedSub()
	if !strings.Contains(decoded, "#GLOBAL-家宽 - 自建 - SG-Direct") || !strings.Contains(decoded, "#GLOBAL-高速 - HK-Node1") {
		t.Fatalf("expected global defaultOperators to run when profile operators=[], got: %s", decoded)
	}

	code, _ = doAdminJSON(t, base, http.MethodPatch, "/api/profiles/"+profID, map[string]any{
		"operators": []map[string]any{
			{
				"type":    "rename",
				"enabled": true,
				"params": map[string]any{
					"regex": map[string]any{
						"enabled": true,
						"rules": []map[string]any{
							{"pattern": "^(.*)$", "replacement": "PROF-$1"},
						},
					},
				},
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("profile operators patch failed: %d", code)
	}

	decoded = fetchDecodedSub()
	if strings.Contains(decoded, "GLOBAL-") {
		t.Fatalf("expected profile operators to override global defaultOperators, got: %s", decoded)
	}
	if !strings.Contains(decoded, "#PROF-家宽 - 自建 - SG-Direct") || !strings.Contains(decoded, "#PROF-高速 - HK-Node1") {
		t.Fatalf("expected profile operators to be applied, got: %s", decoded)
	}
}
