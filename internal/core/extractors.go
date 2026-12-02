package core

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	clashYAMLHeaderRe = regexp.MustCompile(`(?i)\b(?:proxies|proxy-providers)\s*:`)
	allWhitespaceRe   = regexp.MustCompile(`\s`)
	base64TestRe      = regexp.MustCompile(`^[A-Za-z0-9+/=]+$`)
	v2raynPrefixRe    = regexp.MustCompile(`(?i)^v2rayn://`)

	ss2022KeyLengths = map[string]int{
		"2022-blake3-aes-128-gcm": 16,
		"2022-blake3-aes-256-gcm": 32,
	}
	ss2022OrderedCiphers = []string{
		"2022-blake3-aes-128-gcm",
		"2022-blake3-aes-256-gcm",
	}
)

func extractClashProxiesFromObject(obj map[string]any) []string {
	var res []string
	proxiesRaw := firstNonNil(obj["proxies"], obj["Proxy"])
	if proxies, ok := proxiesRaw.([]any); ok {
		for _, item := range proxies {
			if m, ok := item.(map[string]any); ok {
				if u := ConvertClashProxyToURL(m); u != "" {
					res = append(res, u)
				}
			}
		}
	}
	if providers, ok := obj["proxy-providers"].(map[string]any); ok {
		for _, pRaw := range providers {
			p, ok := pRaw.(map[string]any)
			if !ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(anyToString(p["type"])), "inline") {
				if payload, ok := p["payload"].([]any); ok {
					for _, item := range payload {
						if m, ok := item.(map[string]any); ok {
							if u := ConvertClashProxyToURL(m); u != "" {
								res = append(res, u)
							}
						}
					}
				}
			}
		}
	}
	return res
}

// ExtractValidNodes extracts valid node URLs from Clash YAML, Sing-Box JSON,
// raw JSON lists, Base64 subscriptions, Surge INI, Quantumult X INI, or plain line lists.
func ExtractValidNodes(text string) []string {
	if text == "" {
		return []string{}
	}
	trimmed := strings.TrimSpace(text)

	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var jsonVal any
		if err := json.Unmarshal([]byte(trimmed), &jsonVal); err == nil {
			if jsonObj, ok := jsonVal.(map[string]any); ok {
				if _, hasOut := jsonObj["outbounds"].([]any); hasOut {
					if nodes := ExtractSingboxNodes(jsonObj); len(nodes) > 0 {
						return nodes
					}
				}
				if nodes := extractClashProxiesFromObject(jsonObj); len(nodes) > 0 {
					return nodes
				}
			}
			var rawNodeList []any
			if arr, ok := jsonVal.([]any); ok {
				rawNodeList = arr
			} else if jsonObj, ok := jsonVal.(map[string]any); ok {
				if arr, ok := jsonObj["nodes"].([]any); ok {
					rawNodeList = arr
				}
			}
			if rawNodeList != nil {
				var nodes []string
				for _, item := range rawNodeList {
					m, ok := item.(map[string]any)
					if !ok {
						continue
					}
					rawURL := strings.TrimSpace(anyToString(m["url"]))
					if rawURL == "" {
						continue
					}
					if !NodeProtocolRegex.MatchString(rawURL) && !v2raynPrefixRe.MatchString(rawURL) {
						continue
					}
					itemName := strings.TrimSpace(anyToString(m["name"]))
					if itemName != "" {
						rawURL = SetNodeName(rawURL, itemName)
					}
					nodes = append(nodes, rawURL)
				}
				if len(nodes) > 0 {
					return nodes
				}
			}
		}
	}

	if clashYAMLHeaderRe.MatchString(text) {
		var loaded any
		if err := yaml.Unmarshal([]byte(text), &loaded); err == nil {
			if yamlObj, ok := loaded.(map[string]any); ok {
				if nodes := extractClashProxiesFromObject(yamlObj); len(nodes) > 0 {
					return nodes
				}
			}
		}
	}

	processed := text
	cleanedText := allWhitespaceRe.ReplaceAllString(text, "")
	norm := NormalizeBase64String(cleanedText)
	if base64TestRe.MatchString(norm) && len(norm) > 20 {
		if dec, err := Base64ToUTF8(norm); err == nil {
			processed = dec
		}
	}

	processed = strings.ReplaceAll(processed, "\r\n", "\n")
	lines := strings.Split(processed, "\n")
	nodes := make([]string, 0)
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if v2raynPrefixRe.MatchString(line) {
			if conv := ParseV2rayNLink(line); conv != "" {
				nodes = append(nodes, conv)
			} else {
				nodes = append(nodes, line)
			}
			continue
		}
		if NodeProtocolRegex.MatchString(line) {
			nodes = append(nodes, line)
			continue
		}
		if surgeURL := ParseSurgeLine(line); surgeURL != "" {
			nodes = append(nodes, surgeURL)
			continue
		}
		if qxURL := ParseQuantumultXLine(line, true); qxURL != "" {
			nodes = append(nodes, qxURL)
		}
	}
	return nodes
}

// --- Sing-Box outbound -> URI extraction ---

func singboxTLSParams(ob map[string]any) [][2]string {
	var params [][2]string
	if tlsObj, ok := ob["tls"].(map[string]any); ok && tlsObj["enabled"] == true {
		if sn := anyToString(tlsObj["server_name"]); sn != "" {
			params = append(params, [2]string{"sni", sn})
		}
		if tlsObj["insecure"] == true {
			params = append(params, [2]string{"allowInsecure", "1"})
		}
		if alpn := readStringList(tlsObj["alpn"]); len(alpn) > 0 {
			params = append(params, [2]string{"alpn", strings.Join(alpn, ",")})
		}
		if utls, ok := tlsObj["utls"].(map[string]any); ok && anyToString(utls["fingerprint"]) != "" {
			params = append(params, [2]string{"fp", anyToString(utls["fingerprint"])})
		}
		if reality, ok := tlsObj["reality"].(map[string]any); ok && reality["enabled"] == true {
			params = append(params, [2]string{"security", "reality"})
			if pbk := anyToString(reality["public_key"]); pbk != "" {
				params = append(params, [2]string{"pbk", pbk})
			}
			if sid := anyToString(reality["short_id"]); sid != "" {
				params = append(params, [2]string{"sid", sid})
			}
		} else {
			params = append(params, [2]string{"security", "tls"})
		}
	}
	if flow := anyToString(ob["flow"]); flow != "" {
		params = append(params, [2]string{"flow", flow})
	}
	if tr, ok := ob["transport"].(map[string]any); ok {
		if t := anyToString(tr["type"]); t != "" && t != "tcp" {
			params = append(params, [2]string{"type", t})
			if p := anyToString(tr["path"]); p != "" {
				params = append(params, [2]string{"path", p})
			}
			hdrs, _ := tr["headers"].(map[string]any)
			var th string
			switch hv := tr["host"].(type) {
			case []any:
				if len(hv) > 0 {
					th = anyToString(hv[0])
				}
			case []string:
				if len(hv) > 0 {
					th = hv[0]
				}
			default:
				th = anyToString(firstNonNil(tr["host"], hdrs["Host"], hdrs["host"]))
			}
			if th != "" {
				params = append(params, [2]string{"host", th})
			}
			if sn := anyToString(tr["service_name"]); sn != "" {
				params = append(params, [2]string{"serviceName", sn})
			}
		}
	}
	return params
}

func buildSingboxQuery(params [][2]string) string {
	qp := &QueryParams{}
	for _, kv := range params {
		if kv[1] != "" {
			qp.Set(kv[0], kv[1])
		}
	}
	qs := qp.String()
	if qs == "" {
		return ""
	}
	return "?" + qs
}

// SingboxOutboundToURL converts a sing-box outbound object to a share URI.
func SingboxOutboundToURL(ob map[string]any) string {
	if ob == nil {
		return ""
	}
	typ := strings.ToLower(anyToString(ob["type"]))
	server := anyToString(ob["server"])
	port := anyToString(firstNonNil(ob["server_port"], ob["port"]))
	name := anyToString(ob["tag"])
	if server == "" || port == "" {
		return ""
	}
	uriServer := FormatURIServer(server)
	hash := ""
	if name != "" {
		hash = "#" + JSEncodeURIComponent(name)
	}

	switch typ {
	case "vless":
		params := singboxTLSParams(ob)
		if enc := anyToString(ob["encryption"]); enc != "" {
			params = append(params, [2]string{"encryption", enc})
		} else {
			params = append(params, [2]string{"encryption", "none"})
		}
		return fmt.Sprintf("vless://%s@%s:%s%s%s", anyToString(ob["uuid"]), uriServer, port, buildSingboxQuery(params), hash)
	case "vmess":
		tr, _ := ob["transport"].(map[string]any)
		hdrs, _ := tr["headers"].(map[string]any)
		tlsObj, _ := ob["tls"].(map[string]any)
		var tHost string
		switch hv := tr["host"].(type) {
		case []any:
			if len(hv) > 0 {
				tHost = anyToString(hv[0])
			}
		default:
			tHost = anyToString(firstNonNil(tr["host"], hdrs["Host"], hdrs["host"]))
		}
		netType := anyToString(tr["type"])
		if netType == "" {
			netType = "tcp"
		}
		tlsVal := ""
		if tlsObj["enabled"] == true {
			tlsVal = "tls"
		}
		obj := &OrderedObject{}
		obj.Set("v", "2")
		obj.Set("ps", name)
		obj.Set("add", server)
		obj.Set("port", port)
		obj.Set("id", ob["uuid"])
		obj.Set("aid", anyToString(firstNonNil(ob["alter_id"], 0)))
		scy := anyToString(ob["security"])
		if scy == "" {
			scy = "auto"
		}
		obj.Set("scy", scy)
		obj.Set("net", netType)
		obj.Set("type", "none")
		obj.Set("host", tHost)
		obj.Set("path", anyToString(tr["path"]))
		obj.Set("tls", tlsVal)
		obj.Set("sni", anyToString(tlsObj["server_name"]))
		js, _ := MarshalOrderedJSON(obj)
		return "vmess://" + UTF8ToBase64URL(js)
	case "trojan":
		params := singboxTLSParams(ob)
		return fmt.Sprintf("trojan://%s@%s:%s%s%s", JSEncodeURIComponent(anyToString(ob["password"])), uriServer, port, buildSingboxQuery(params), hash)
	case "shadowsocks":
		method := anyToString(ob["method"])
		if method == "" {
			method = "aes-256-gcm"
		}
		pwd := anyToString(ob["password"])
		ui := strings.TrimRight(UTF8ToBase64(method+":"+pwd), "=")
		return fmt.Sprintf("ss://%s@%s:%s%s", ui, uriServer, port, hash)
	case "hysteria2", "hy2":
		params := singboxTLSParams(ob)
		if obfs, ok := ob["obfs"].(map[string]any); ok && anyToString(obfs["type"]) != "" {
			params = append(params, [2]string{"obfs", anyToString(obfs["type"])})
			if p := anyToString(obfs["password"]); p != "" {
				params = append(params, [2]string{"obfs-password", p})
			}
		}
		return fmt.Sprintf("hysteria2://%s@%s:%s%s%s", JSEncodeURIComponent(anyToString(ob["password"])), uriServer, port, buildSingboxQuery(params), hash)
	case "tuic":
		params := singboxTLSParams(ob)
		if cc := anyToString(ob["congestion_control"]); cc != "" {
			params = append(params, [2]string{"congestion_control", cc})
		}
		auth := JSEncodeURIComponent(anyToString(ob["uuid"])) + ":" + JSEncodeURIComponent(anyToString(ob["password"]))
		return fmt.Sprintf("tuic://%s@%s:%s%s%s", auth, uriServer, port, buildSingboxQuery(params), hash)
	case "anytls":
		params := singboxTLSParams(ob)
		return fmt.Sprintf("anytls://%s@%s:%s%s%s", JSEncodeURIComponent(anyToString(ob["password"])), uriServer, port, buildSingboxQuery(params), hash)
	}
	return ""
}

// ExtractSingboxNodes extracts supported outbounds from a sing-box JSON config object.
func ExtractSingboxNodes(config map[string]any) []string {
	if config == nil {
		return nil
	}
	outbounds, ok := config["outbounds"].([]any)
	if !ok {
		return nil
	}
	var res []string
	for _, item := range outbounds {
		if ob, ok := item.(map[string]any); ok {
			if u := SingboxOutboundToURL(ob); u != "" {
				res = append(res, u)
			}
		}
	}
	return res
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// --- SS2022 Validator & Fixer ---

// ValidateSS2022Node validates Shadowsocks 2022 cipher key lengths.
func ValidateSS2022Node(nodeURL string) SS2022ValidationResult {
	if nodeURL == "" || !strings.HasPrefix(nodeURL, "ss://") {
		return SS2022ValidationResult{Valid: true}
	}
	atIdx := strings.IndexByte(nodeURL, '@')
	hashIdx := strings.IndexByte(nodeURL, '#')
	if atIdx == -1 {
		end := len(nodeURL)
		if hashIdx != -1 {
			end = hashIdx
		}
		poss := nodeURL[5:end]
		if regexp.MustCompile(`^[A-Za-z0-9+/=_-]+$`).MatchString(poss) {
			return SS2022ValidationResult{Valid: true}
		}
		return SS2022ValidationResult{Valid: true, Warning: "SS 节点格式不标准 (缺少 @)"}
	}
	b64Part := nodeURL[5:atIdx]
	decBytes, err := DecodeBase64StrictAtob(b64Part)
	if err != nil {
		return SS2022ValidationResult{Valid: true, Warning: fmt.Sprintf("无法解码 SS 节点: %v", err)}
	}
	decoded := string(decBytes)
	colIdx := strings.IndexByte(decoded, ':')
	if colIdx == -1 {
		return SS2022ValidationResult{Valid: true, Warning: "SS 节点格式不标准 (缺少 :)"}
	}
	cipher := decoded[:colIdx]
	password := decoded[colIdx+1:]
	if !strings.HasPrefix(cipher, "2022-") {
		return SS2022ValidationResult{Valid: true}
	}
	expectedLen, ok := ss2022KeyLengths[cipher]
	if !ok {
		return SS2022ValidationResult{Valid: true, Warning: "未知的 SS 2022 加密方式: " + cipher}
	}
	keyBytes, err := DecodeBase64StrictAtob(password)
	if err != nil {
		prefix := password
		if len(prefix) > 20 {
			prefix = prefix[:20]
		}
		return SS2022ValidationResult{
			Valid: false,
			Error: fmt.Sprintf("SS 2022 密码不是有效的 Base64: %v", err),
			Details: &SS2022ValidationDetails{
				Cipher:   cipher,
				Password: prefix + "...",
			},
		}
	}
	if len(keyBytes) != expectedLen {
		actual := len(keyBytes)
		suggestion := "请联系节点提供商修正配置"
		var suggestedCipher *string
		for _, cName := range ss2022OrderedCiphers {
			if ss2022KeyLengths[cName] == actual {
				cCopy := cName
				suggestedCipher = &cCopy
				suggestion = "建议使用 " + cName + " 加密方式"
				break
			}
		}
		return SS2022ValidationResult{
			Valid: false,
			Error: "SS 2022 密钥长度不匹配",
			Details: &SS2022ValidationDetails{
				Cipher:            cipher,
				ExpectedKeyLength: expectedLen,
				ActualKeyLength:   &actual,
				SuggestedCipher:   suggestedCipher,
				Suggestion:        suggestion,
			},
		}
	}
	return SS2022ValidationResult{Valid: true}
}

// FixSS2022Node attempts to fix mismatched SS2022 cipher names based on decoded key length.
func FixSS2022Node(nodeURL string) SS2022FixResult {
	val := ValidateSS2022Node(nodeURL)
	if val.Valid || val.Details == nil || val.Details.SuggestedCipher == nil {
		reason := "无法自动修复"
		if val.Valid {
			reason = "节点配置正确,无需修复"
		}
		return SS2022FixResult{
			Fixed:       false,
			OriginalURL: nodeURL,
			Reason:      reason,
		}
	}
	atIdx := strings.IndexByte(nodeURL, '@')
	b64Part := nodeURL[5:atIdx]
	serverPart := nodeURL[atIdx:]
	decBytes, err := DecodeBase64StrictAtob(b64Part)
	if err != nil {
		return SS2022FixResult{Fixed: false, OriginalURL: nodeURL, Error: fmt.Sprintf("修复失败: %v", err)}
	}
	decoded := string(decBytes)
	colIdx := strings.IndexByte(decoded, ':')
	if colIdx == -1 {
		return SS2022FixResult{Fixed: false, OriginalURL: nodeURL, Error: "修复失败: 缺少 :"}
	}
	password := decoded[colIdx+1:]
	suggested := *val.Details.SuggestedCipher
	fixedURL := "ss://" + UTF8ToBase64(suggested+":"+password) + serverPart
	return SS2022FixResult{
		Fixed:       true,
		OriginalURL: nodeURL,
		FixedURL:    fixedURL,
		Changes: &SS2022FixChanges{
			From:   val.Details.Cipher,
			To:     suggested,
			Reason: val.Details.Suggestion,
		},
	}
}
