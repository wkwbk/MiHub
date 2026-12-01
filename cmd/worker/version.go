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
