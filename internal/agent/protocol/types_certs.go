package protocol

// CertInfo describes a TLS certificate managed locally on a Worker node.
type CertInfo struct {
	Domain    string   `json:"domain"`
	DNSNames  []string `json:"dnsNames,omitempty"`
	CertFile  string   `json:"certFile"`
	KeyFile   string   `json:"keyFile"`
	KeyType   string   `json:"keyType,omitempty"`
	Issuer    string   `json:"issuer,omitempty"`
	NotAfter  string   `json:"notAfter,omitempty"`
	DaysLeft  int      `json:"daysLeft"`
	UpdatedAt string   `json:"updatedAt,omitempty"`
}

// DNSProviderInfo describes a configured DNS credential (secret tokens redacted).
type DNSProviderInfo struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	IsDefault     bool   `json:"isDefault"`
	HasToken      bool   `json:"hasToken"`
	TokenHint     string `json:"tokenHint,omitempty"`
	AccessKeyHint string `json:"accessKeyHint,omitempty"`
	CreatedAt     string `json:"createdAt,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

// ManagedCertInfo describes a certificate centrally issued/managed on Master Agent.
type ManagedCertInfo struct {
	Domain             string   `json:"domain"`
	Domains            []string `json:"domains,omitempty"`
	Email              string   `json:"email,omitempty"`
	KeyType            string   `json:"keyType,omitempty"`
	Issuer             string   `json:"issuer,omitempty"`
	NotAfter           string   `json:"notAfter,omitempty"`
	DaysLeft           int      `json:"daysLeft"`
	UpdatedAt          string   `json:"updatedAt,omitempty"`
	Method             string   `json:"method,omitempty"`
	DNSProviderID      string   `json:"dnsProviderId,omitempty"`
	DNSProviderName    string   `json:"dnsProviderName,omitempty"`
	AutoRenew          bool     `json:"autoRenew"`
	AutoSyncNewWorkers bool     `json:"autoSyncNewWorkers,omitempty"`
	UsedByPanelTLS     bool     `json:"usedByPanelTls,omitempty"`
	LastError          string   `json:"lastError,omitempty"`
	TargetWorkerIDs    []string `json:"targetWorkerIds,omitempty"`
}
