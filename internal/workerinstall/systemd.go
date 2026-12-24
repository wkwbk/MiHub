package workerinstall

import (
	"fmt"
	"path"
	"strings"
)

// PathUnderHomeDir reports whether p resides inside /root, /home, or /run/user.
func PathUnderHomeDir(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	clean := path.Clean(trimmed)
	return clean == "/root" || strings.HasPrefix(clean, "/root/") ||
		clean == "/home" || strings.HasPrefix(clean, "/home/") ||
		clean == "/run/user" || strings.HasPrefix(clean, "/run/user/")
}

// RenderWorkerServiceUnit renders the systemd unit file contents for mihub-worker.service.
func RenderWorkerServiceUnit(workerEtcDir, workerBin string, readOnlyHome bool) string {
	protectHome := "true"
	if readOnlyHome {
		protectHome = "read-only"
	}
	etcDir := SanitizeSingleLine(workerEtcDir)
	binPath := SanitizeSingleLine(workerBin)
	return fmt.Sprintf(`[Unit]
Description=MiHub Headless Worker Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=%s
EnvironmentFile=%s/worker.env
ExecStart=%s
Restart=always
RestartSec=3
TimeoutStopSec=15s
LimitNOFILE=65536
PrivateTmp=true
ProtectHome=%s
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
LockPersonality=true
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
`, etcDir, etcDir, binPath, protectHome)
}
