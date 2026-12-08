package workerinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var (
	nonSlugRe   = regexp.MustCompile(`[^a-z0-9-]+`)
	multiDashRe = regexp.MustCompile(`-+`)
)

// SanitizeIDSlug normalizes raw into a lowercase hyphenated identifier slug up to 24 bytes.
func SanitizeIDSlug(raw string) string {
	s := strings.ToLower(raw)
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = multiDashRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 24 {
		s = s[:24]
	}
	return s
}

// ReadMachineID reads the Linux host's stable systemd/D-Bus machine ID if available.
func ReadMachineID() string {
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, err := os.ReadFile(p); err == nil {
			if id := strings.TrimSpace(string(b)); id != "" {
				return id
			}
		}
	}
	return ""
}

// BuildDefaultWorkerIDWithMachineID deterministically builds a worker-<slug>-<hash6> identifier from host metadata.
func BuildDefaultWorkerIDWithMachineID(workerName, hostName, publicHost, machineID string) string {
	slug := SanitizeIDSlug(workerName)
	if slug == "" {
		slug = SanitizeIDSlug(hostName)
	}
	if slug == "" {
		slug = "node"
	}
	sum := sha256.Sum256([]byte(machineID + "|" + publicHost + "|" + workerName))
	return fmt.Sprintf("worker-%s-%s", slug, hex.EncodeToString(sum[:])[:6])
}

// BuildDefaultWorkerID builds a deterministic default worker ID reading the local machine ID.
func BuildDefaultWorkerID(workerName, hostName, publicHost string) string {
	return BuildDefaultWorkerIDWithMachineID(workerName, hostName, publicHost, ReadMachineID())
}
