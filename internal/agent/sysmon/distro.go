package sysmon

import (
	"os"
	"runtime"
	"strings"
	"sync"
)

var (
	osDistroOnce  sync.Once
	osDistroValue string
)

var distroDisplayNames = map[string]string{
	"debian":              "Debian",
	"ubuntu":              "Ubuntu",
	"alpine":              "Alpine",
	"centos":              "CentOS",
	"rocky":               "Rocky",
	"almalinux":           "AlmaLinux",
	"fedora":              "Fedora",
	"arch":                "Arch",
	"kali":                "Kali",
	"ol":                  "Oracle",
	"amzn":                "Amazon",
	"rhel":                "RHEL",
	"nixos":               "NixOS",
	"gentoo":              "Gentoo",
	"openwrt":             "OpenWrt",
	"opensuse-leap":       "openSUSE",
	"opensuse-tumbleweed": "openSUSE",
	"opensuse":            "openSUSE",
	"sles":                "SLES",
	"manjaro":             "Manjaro",
	"void":                "Void",
	"raspbian":            "Raspbian",
	"armbian":             "Armbian",
}

var rollingDistroIDs = map[string]bool{
	"arch":                true,
	"opensuse-tumbleweed": true,
	"gentoo":              true,
}

// DetectOSDistro returns a concise Linux distribution label (e.g. "Debian 12", "Ubuntu 24.04").
// Returns an empty string on non-Linux hosts or if os-release cannot be read.
func DetectOSDistro() string {
	osDistroOnce.Do(func() {
		if runtime.GOOS != "linux" {
			return
		}
		for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
			raw, err := os.ReadFile(path)
			if err == nil {
				if parsed := ParseOSRelease(string(raw)); parsed != "" {
					osDistroValue = parsed
					return
				}
			}
		}
	})
	return osDistroValue
}

func unquoteOSReleaseValue(val string) string {
	val = strings.TrimSpace(val)
	if len(val) >= 2 {
		if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
			val = val[1 : len(val)-1]
			val = strings.ReplaceAll(val, `\"`, `"`)
			val = strings.ReplaceAll(val, `\\`, `\`)
		}
	}
	return strings.TrimSpace(val)
}

func normalizeDistroVersion(ver string) string {
	ver = strings.TrimSpace(ver)
	if ver == "" {
		return ""
	}
	parts := strings.Split(ver, ".")
	if len(parts) >= 3 {
		allNumeric := true
		for _, p := range parts {
			if p == "" {
				allNumeric = false
				break
			}
			for i := 0; i < len(p); i++ {
				if p[i] < '0' || p[i] > '9' {
					allNumeric = false
					break
				}
			}
			if !allNumeric {
				break
			}
		}
		if allNumeric {
			return parts[0] + "." + parts[1]
		}
	}
	return ver
}

func trimOSReleaseSuffix(name string) string {
	for _, suffix := range []string{" GNU/Linux", " Linux"} {
		if strings.HasSuffix(name, suffix) {
			name = strings.TrimSpace(strings.TrimSuffix(name, suffix))
		}
	}
	return name
}

// ParseOSRelease parses /etc/os-release contents into a concise distro + version label.
func ParseOSRelease(raw string) string {
	fields := make(map[string]string)
	for rem := raw; rem != ""; {
		var line string
		if nl := strings.IndexByte(rem, '\n'); nl >= 0 {
			line = rem[:nl]
			rem = rem[nl+1:]
		} else {
			line = rem
			rem = ""
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := unquoteOSReleaseValue(line[eq+1:])
		if key != "" && val != "" {
			fields[key] = val
		}
	}

	id := strings.ToLower(fields["ID"])
	name := distroDisplayNames[id]
	if name == "" {
		if rawName := trimOSReleaseSuffix(fields["NAME"]); rawName != "" {
			name = rawName
		} else if pretty := trimOSReleaseSuffix(fields["PRETTY_NAME"]); pretty != "" {
			name = pretty
		} else if id != "" {
			name = strings.ToUpper(id[:1]) + id[1:]
		}
	}
	if name == "" {
		return ""
	}

	if rollingDistroIDs[id] {
		return name
	}

	if ver := normalizeDistroVersion(fields["VERSION_ID"]); ver != "" {
		if strings.HasSuffix(name, " "+ver) || name == ver {
			return name
		}
		return name + " " + ver
	}
	return name
}
