package events

import "context"

// Domain event topic identifiers.
const (
	TopicAudit           = "audit"
	TopicPanelNotify     = "panel.notify"
	TopicBackupRestored  = "backup.restored"
	TopicNodesSynced     = "agent.nodes_synced"
	TopicSettingsUpdated = "settings.updated"
)

// AuditEvent represents a security/operations audit event emitted by HTTP handlers or background services.
type AuditEvent struct {
	Timestamp int64
	Category  string
	Action    string
	Actor     string
	IP        string
	ReqID     string
	Target    string
	Status    string
	Detail    map[string]any
}

// PanelNotificationEvent requests outbound panel notification delivery (Telegram / Webhook).
type PanelNotificationEvent struct {
	SettingsMain  map[string]any
	EventType     string
	Title         string
	HTMLBody      string
	PlainBody     string
	OnUndelivered func(ctx context.Context)
}

// BackupRestoredEvent notifies downstream modules after a non-dry-run backup restore completes.
type BackupRestoredEvent struct {
	SettingsMain map[string]any
}

// NodesSyncedEvent notifies caches that Agent Hub node synchronization added or removed persisted nodes.
type NodesSyncedEvent struct{}

// SettingsUpdatedEvent notifies subscribers that main panel settings were persisted.
type SettingsUpdatedEvent struct {
	OldSettings     map[string]any
	NewSettings     map[string]any
	PreferencesOnly bool
}
