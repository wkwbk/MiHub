package backup

import (
	"encoding/json"

	"github.com/wkwbk/MiHub/internal/repo"
)

// AgentStateSyncer decouples MasterServer snapshot export/import from internal/backup.
type AgentStateSyncer interface {
	ExportStateSnapshot() (map[string]any, error)
	ImportStateSnapshot(raw any) (map[string]int, error)
}

// ExportOptions configures backup JSON export.
type ExportOptions struct {
	Scope             string // "full" (default) | "dataAndSettings" | "dataOnly"
	Trigger           string // "local-export" | "manual" | "cron" | "pre-restore" | "import"
	IncludeAgentState *bool
	IncludeAccessLogs bool
}

// RestoreOptions configures backup JSON restore.
type RestoreOptions struct {
	Scope             string
	Password          string
	DryRun            bool
	CreateSnapshot    *bool
	RestoreAgentState *bool
}

// CollectionDiff summarizes preflight changes for dry-run preview.
type CollectionDiff struct {
	Add       int `json:"add"`
	Update    int `json:"update"`
	Delete    int `json:"delete"`
	Unchanged int `json:"unchanged"`
	Remote    int `json:"remote,omitempty"`
	Manual    int `json:"manual,omitempty"`
}

// BackupPayload represents the v3 MiHub full backup JSON envelope.
type BackupPayload struct {
	Version           int             `json:"version"`
	App               string          `json:"app"`
	Type              string          `json:"type"`
	Scope             string          `json:"scope"`
	ExportedAt        string          `json:"exportedAt"`
	Source            map[string]any  `json:"source"`
	AgentBackupStatus string          `json:"agentBackupStatus,omitempty"`
	Data              BackupDataBlock `json:"data"`
}

// BackupDataBlock holds all persistent collections, settings, credentials, and agent state.
type BackupDataBlock struct {
	Subscriptions        []map[string]any           `json:"subscriptions"`
	Profiles             []map[string]any           `json:"profiles"`
	UserSubscriptions    []repo.UserSubscription    `json:"userSubscriptions,omitempty"`
	UserSubIPs           []repo.UserSubIPRecord     `json:"userSubIps,omitempty"`
	UserShortLinks       []repo.UserShortLinkRecord `json:"userShortLinks,omitempty"`
	ProfileMembers       []map[string]any           `json:"profileMembers,omitempty"`
	ProfileShares        []map[string]any           `json:"profileShares,omitempty"`
	ProfileShareIPs      []map[string]any           `json:"profileShareIps,omitempty"`
	ProfileShortLinks    []map[string]any           `json:"profileShortLinks,omitempty"`
	MemberTrafficHistory []repo.MemberTrafficRecord `json:"memberTrafficHistory,omitempty"`
	RuleTemplates        []map[string]any           `json:"ruleTemplates"`
	Settings             map[string]any             `json:"settings"`
	AuthSettings         map[string]any             `json:"authSettings,omitempty"`
	PanelTLSSettings     map[string]any             `json:"panelTlsSettings,omitempty"`
	ExtraSettings        map[string]json.RawMessage `json:"extraSettings,omitempty"`
	Clients              any                        `json:"clients,omitempty"`
	PublicCores          any                        `json:"publicCores,omitempty"`
	PublicLinks          any                        `json:"publicLinks,omitempty"`
	PublicIcons          []repo.PublicIconRecord    `json:"publicIcons,omitempty"`
	Guestbook            []map[string]any           `json:"guestbook,omitempty"`
	AccessLogs           []map[string]any           `json:"accessLogs,omitempty"`
	AnalyticsEvents      []repo.AnalyticsEvent      `json:"analyticsEvents,omitempty"`
	AgentMasterState     map[string]any             `json:"agentMasterState,omitempty"`
}

// WebdavConfig stores WebDAV client parameters.
type WebdavConfig struct {
	Enabled             bool
	Endpoint            string
	Username            string
	Password            string
	EncryptionPassword  string
	RemotePath          string
	FilenameTemplate    string
	BackupScope         string
	IncludeAgentState   bool
	IncludeSQLiteBackup bool
	AutoBackup          bool
	Interval            string
	RetentionCount      int
}

// RemoteRunOptions configures optional per-run overrides for remote (WebDAV/R2) backups.
type RemoteRunOptions struct {
	Scope               string
	IncludeAgentState   *bool
	IncludeSQLiteBackup *bool
}

// WebdavFileEntry describes one remote WebDAV backup file.
type WebdavFileEntry struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
	Kind string `json:"kind,omitempty"`
}

// R2Config stores Cloudflare R2 (S3-compatible) client parameters.
type R2Config struct {
	Enabled             bool
	AccountID           string
	Endpoint            string
	Region              string
	Bucket              string
	AccessKeyID         string
	SecretAccessKey     string
	EncryptionPassword  string
	Prefix              string
	FilenameTemplate    string
	BackupScope         string
	IncludeAgentState   bool
	IncludeSQLiteBackup bool
	AutoBackup          bool
	Interval            string
	RetentionCount      int
}

// R2FileEntry describes one remote R2 backup object.
type R2FileEntry struct {
	Path         string `json:"path"`
	Name         string `json:"name,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Size         int64  `json:"size,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
}
