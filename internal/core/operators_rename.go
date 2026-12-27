package core

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2"
)

type compiledRenameRule struct {
	re          *regexp2.Regexp
	global      bool
	replacement string
}

func compileRenameRules(rules []RegexRule) []compiledRenameRule {
	if len(rules) == 0 {
		return nil
	}
	compiled := make([]compiledRenameRule, 0, len(rules))
	for _, rule := range rules {
		if rule.Pattern == "" || !IsSafeUserRegexPattern(rule.Pattern, 512) {
			continue
		}
		fl := rule.Flags
		if fl == "" {
			fl = "gi"
		}
		flagsNoG := strings.ReplaceAll(strings.ReplaceAll(fl, "g", ""), "y", "")
		re, err := CompileUserRegex(rule.Pattern, flagsNoG)
		if err != nil {
			continue
		}
		compiled = append(compiled, compiledRenameRule{
			re:          re,
			global:      strings.ContainsRune(fl, 'g'),
			replacement: rule.Replacement,
		})
	}
	return compiled
}

func applyCompiledRegexRename(name string, compiled []compiledRenameRule, record *NodeRecord, renderRepl func(string) string) string {
	res := name
	var groups map[string]string
	if record != nil && record.RegexGroups != nil {
		groups = record.RegexGroups
	} else {
		groups = make(map[string]string)
	}

	for _, rule := range compiled {
		repl := rule.replacement
		if renderRepl != nil && strings.ContainsRune(repl, '{') {
			repl = renderRepl(repl)
		}
		next, captured, ok := userRegexReplaceCompiled(rule.re, rule.global, res, repl)
		if !ok {
			continue
		}
		for k, v := range captured {
			groups[k] = v
		}
		res = next
	}

	if record != nil {
		record.RegexGroups = groups
	}
	return strings.TrimSpace(res)
}

func applyTemplateModifier(key string, val any, modifier string, record *NodeRecord) string {
	s := anyToString(val)
	switch modifier {
	case "UPPER":
		return strings.ToUpper(s)
	case "lower":
		return strings.ToLower(s)
	case "Title":
		if s == "" {
			return ""
		}
		runes := []rune(s)
		runes[0] = unicode.ToUpper(runes[0])
		return string(runes)
	case "zh":
		if key == "region" && record != nil && record.RegionZh != "" {
			return record.RegionZh
		}
		if key == "region" {
			return toRegionZh(s)
		}
		return s
	default:
		if key == "index" && digitsOnlyRe.MatchString(modifier) {
			width, _ := strconv.Atoi(modifier)
			numStr := anyToString(val)
			if len(numStr) < width {
				return strings.Repeat("0", width-len(numStr)) + numStr
			}
			return numStr
		}
		return s
	}
}

// RenderTemplate renders `{var}` and `{var:MODIFIER}` including regex capture groups `{g1}` / `{g_name}`.
func RenderTemplate(template string, vars map[string]any, record *NodeRecord) string {
	out := templateTokenRe.ReplaceAllStringFunc(template, func(tok string) string {
		m := templateTokenRe.FindStringSubmatch(tok)
		key := m[1]
		mod := m[2]

		var val any
		found := false
		if vars != nil {
			val, found = vars[key]
		}
		if !found && strings.HasPrefix(key, "g") && record != nil && record.RegexGroups != nil {
			gKey := key[1:]
			if strings.HasPrefix(gKey, "_") {
				gKey = gKey[1:]
			}
			if gv, ok := record.RegexGroups[gKey]; ok {
				val = gv
				found = true
			}
		}
		if !found || val == nil {
			return ""
		}
		if mod != "" {
			return applyTemplateModifier(key, val, mod, record)
		}
		return anyToString(val)
	})
	return strings.TrimSpace(out)
}

func resolveRecordSubName(r *NodeRecord, ctx *OperatorContext) string {
	if r != nil && r.SubName != "" {
		return r.SubName
	}
	if r != nil && r.ExtraFields != nil {
		if s, ok := r.ExtraFields["subName"].(string); ok {
			return s
		}
	}
	if ctx != nil {
		return ctx.SubName
	}
	return ""
}

func opRename(records []*NodeRecord, params map[string]any, ctx *OperatorContext) []*NodeRecord {
	if params == nil {
		return records
	}
	res := append([]*NodeRecord(nil), records...)

	if regexCfg, ok := params["regex"].(map[string]any); ok && regexCfg["enabled"] == true {
		rules := normalizeRules(regexCfg["rules"])
		if compiled := compileRenameRules(rules); len(compiled) > 0 {
			for i, r := range res {
				enriched := EnsureRegionInfo(r, true)
				vars := map[string]any{
					"name":     r.Name,
					"protocol": r.Protocol,
					"region":   enriched.Region,
					"regionZh": enriched.RegionZh,
					"emoji":    enriched.Emoji,
					"server":   r.Server,
					"port":     r.Port,
					"subName":  resolveRecordSubName(r, ctx),
				}
				newName := applyCompiledRegexRename(r.Name, compiled, r, func(tpl string) string {
					return RenderTemplate(tpl, vars, r)
				})
				if newName != r.Name {
					cp := *r
					cp.Name = newName
					if cp.IR != nil {
						cp.IR = SetNodeIRName(cp.IR, newName)
						if cp.IR.SourceURL != "" {
							cp.URL = cp.IR.SourceURL
						} else {
							cp.URL = SetNodeName(r.URL, newName)
						}
					} else {
						cp.URL = SetNodeName(r.URL, newName)
					}
					cp.Region = ""
					cp.RegionZh = ""
					cp.Emoji = ""
					res[i] = &cp
				}
			}
		}
	}

	if tplCfg, ok := params["template"].(map[string]any); ok && tplCfg["enabled"] == true {
		tplStr := anyToString(tplCfg["template"])
		if tplStr != "" {
			enableEmoji := true
			if b, ok := firstNonNil(tplCfg["enableEmoji"], params["enableEmoji"]).(bool); ok {
				enableEmoji = b
			}
			indexPad := 0
			if f, ok := anyToFiniteFloat(tplCfg["indexPad"]); ok && f > 0 {
				indexPad = int(f)
			}
			regionAlias := toStringMap(tplCfg["regionAlias"])
			protocolAlias := toStringMap(tplCfg["protocolAlias"])
			counters := make(map[string]int)
			scope := anyToString(tplCfg["indexScope"])
			if scope == "" {
				scope = "region"
			}
			offsetVal := 1
			if off, ok := anyToFiniteFloat(firstNonNil(tplCfg["offset"], tplCfg["indexStart"])); ok && off != 0 {
				offsetVal = int(off)
			}
			for i, r := range res {
				enriched := EnsureRegionInfo(r, enableEmoji)
				rz := enriched.RegionZh
				if rz == "" {
					rz = "Other"
				}
				gk := "global"
				switch scope {
				case "region":
					gk = "r:" + rz
				case "protocol":
					gk = "p:" + r.Protocol
				case "regionProtocol":
					gk = "rp:" + rz + "|" + r.Protocol
				}
				counters[gk]++
				groupIdx := counters[gk]
				regText := enriched.Region
				if a, exists := regionAlias[regText]; exists {
					regText = a
				}
				proText := r.Protocol
				if a, exists := protocolAlias[proText]; exists {
					proText = a
				}
				var indexVal any = groupIdx + offsetVal - 1
				if indexPad > 0 {
					idxStr := strconv.Itoa(groupIdx + offsetVal - 1)
					if len(idxStr) < indexPad {
						idxStr = strings.Repeat("0", indexPad-len(idxStr)) + idxStr
					}
					indexVal = idxStr
				}
				vars := map[string]any{
					"name":        r.Name,
					"protocol":    proText,
					"region":      regText,
					"regionZh":    enriched.RegionZh,
					"emoji":       enriched.Emoji,
					"server":      r.Server,
					"port":        r.Port,
					"subName":     resolveRecordSubName(r, ctx),
					"index":       indexVal,
					"globalIndex": i + offsetVal,
				}
				newName := RenderTemplate(tplStr, vars, r)
				if newName != r.Name {
					cp := *r
					cp.Name = newName
					if cp.IR != nil {
						cp.IR = SetNodeIRName(cp.IR, newName)
						if cp.IR.SourceURL != "" {
							cp.URL = cp.IR.SourceURL
						} else {
							cp.URL = SetNodeName(r.URL, newName)
						}
					} else {
						cp.URL = SetNodeName(r.URL, newName)
					}
					cp.Region = ""
					cp.RegionZh = ""
					cp.Emoji = ""
					res[i] = &cp
				}
			}
		}
	}

	return res
}
