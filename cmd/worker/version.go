package main

import (
	"regexp"
	"strings"
)

var coreVersionRe = regexp.MustCompile(`(?i)\bv?(\d+\.\d+(?:\.\d+)?(?:-[0-9A-Za-z.-]+)?)\b`)

// parseCoreVersion extracts a compact semantic version (e.g. "v26.11.9") from
// raw `xray version` or `sing-box version` output.
func parseCoreVersion(raw string) string {
	firstLine := ""
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			firstLine = trimmed
			break
		}
	}
	if firstLine == "" {
		return ""
	}
	if m := coreVersionRe.FindStringSubmatch(firstLine); len(m) >= 2 {
		return "v" + m[1]
	}
	return firstLine
}

// parseCoreBannerVersion extracts a semantic version only when line matches
// the core's startup banner prefix, preventing arbitrary log lines from being
// misinterpreted as version strings.
func parseCoreBannerVersion(coreName, line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	switch coreName {
	case "xray":
		if strings.HasPrefix(lower, "xray ") {
			return parseCoreVersion(trimmed)
		}
	case "sing-box":
		if strings.HasPrefix(lower, "sing-box version ") {
			return parseCoreVersion(trimmed)
		}
	}
	return ""
}
