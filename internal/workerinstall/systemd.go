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
	binDir := SanitizeSingleLine(path.Dir(binPath))
	if binDir == "" || binDir == "." {
		binDir = "/usr/local/bin"
	}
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
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ReadWritePaths=-%s -%s -/usr/local/share/xray
ProtectHome=%s
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
ProtectClock=true
ProtectKernelLogs=true
ProtectHostname=true
RestrictNamespaces=true
LockPersonality=true
RestrictSUIDSGID=true
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_BIND_SERVICE CAP_NET_RAW CAP_DAC_OVERRIDE CAP_FOWNER CAP_CHOWN CAP_KILL

[Install]
WantedBy=multi-user.target
`, etcDir, etcDir, binPath, etcDir, binDir, protectHome)
}
