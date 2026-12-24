package workerinstall

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Paths holds filesystem paths used when installing or uninstalling a headless Worker node.
type Paths struct {
	WorkerBin    string
	WorkerEtcDir string
	SystemdDir   string
	XrayBin      string
	XrayAssetDir string
	SingboxBin   string
}

// DefaultPaths returns the standard Linux filesystem paths for MiHub Worker installations.
func DefaultPaths() Paths {
	return Paths{
		WorkerBin:    "/usr/local/bin/mihub-worker",
		WorkerEtcDir: "/etc/mihub-worker",
		SystemdDir:   "/etc/systemd/system",
		XrayBin:      "/usr/local/bin/xray",
		XrayAssetDir: "/usr/local/share/xray",
		SingboxBin:   "/usr/local/bin/sing-box",
	}
}

// LoadPaths populates Paths from lookupEnv overrides (defaulting nil to os.LookupEnv) with standard Linux defaults.
func LoadPaths(lookupEnv func(string) (string, bool)) Paths {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	def := DefaultPaths()
	get := func(key, fallback string) string {
		if v, ok := lookupEnv(key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		return fallback
	}
	return Paths{
		WorkerBin:    get("MIHUB_WORKER_BIN", def.WorkerBin),
		WorkerEtcDir: get("MIHUB_WORKER_ETC_DIR", def.WorkerEtcDir),
		SystemdDir:   get("MIHUB_SYSTEMD_DIR", def.SystemdDir),
		XrayBin:      get("MIHUB_XRAY_BIN", def.XrayBin),
		XrayAssetDir: get("MIHUB_XRAY_ASSET_DIR", def.XrayAssetDir),
		SingboxBin:   get("MIHUB_SINGBOX_BIN", def.SingboxBin),
	}
}

// WithDefaults fills any unset fields in p with DefaultPaths().
func (p Paths) WithDefaults() Paths {
	def := DefaultPaths()
	if strings.TrimSpace(p.WorkerBin) == "" {
		p.WorkerBin = def.WorkerBin
	}
	if strings.TrimSpace(p.WorkerEtcDir) == "" {
		p.WorkerEtcDir = def.WorkerEtcDir
	}
	if strings.TrimSpace(p.SystemdDir) == "" {
		p.SystemdDir = def.SystemdDir
	}
	if strings.TrimSpace(p.XrayBin) == "" {
		p.XrayBin = def.XrayBin
	}
	if strings.TrimSpace(p.XrayAssetDir) == "" {
		p.XrayAssetDir = def.XrayAssetDir
	}
	if strings.TrimSpace(p.SingboxBin) == "" {
		p.SingboxBin = def.SingboxBin
	}
	return p
}

// EnvSpec describes fields rendered into worker.env for mihub-worker.service.
type EnvSpec struct {
	MasterURL     string
	Token         string
	Mode          string
	ListenAddr    string
	WSPath        string
	TLSCert       string
	TLSKey        string
	TLSDomain     string
	TLSSelfSigned bool
	ProxyURL      string
	TLSInsecure   bool
	WorkerID      string
	WorkerName    string
	Region        string
	PublicHost    string
	GitHubProxy   string
	Repo          string
	DryRun        bool
	Paths         Paths
}

// SanitizeSingleLine removes CR, LF, and NUL bytes so interpolated values cannot inject extra lines or directives.
func SanitizeSingleLine(v string) string {
	return strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(v)
}

// ValidateNoControlChars returns an error if val contains CR, LF, or NUL bytes.
func ValidateNoControlChars(field, val string) error {
	if strings.ContainsAny(val, "\r\n\x00") {
		return fmt.Errorf("%s contains forbidden control characters (CR/LF/NUL)", field)
	}
	return nil
}

// ValidateEnvSpec verifies that none of the rendered EnvSpec fields contain newline or NUL control characters.
func ValidateEnvSpec(spec EnvSpec) error {
	p := spec.Paths.WithDefaults()
	checks := []struct {
		name string
		val  string
	}{
		{"MasterURL", spec.MasterURL},
		{"Token", spec.Token},
		{"Mode", spec.Mode},
		{"ListenAddr", spec.ListenAddr},
		{"WSPath", spec.WSPath},
		{"TLSCert", spec.TLSCert},
		{"TLSKey", spec.TLSKey},
		{"TLSDomain", spec.TLSDomain},
		{"ProxyURL", spec.ProxyURL},
		{"WorkerID", spec.WorkerID},
		{"WorkerName", spec.WorkerName},
		{"Region", spec.Region},
		{"PublicHost", spec.PublicHost},
		{"GitHubProxy", spec.GitHubProxy},
		{"Repo", spec.Repo},
		{"Paths.WorkerEtcDir", p.WorkerEtcDir},
		{"Paths.XrayBin", p.XrayBin},
		{"Paths.XrayAssetDir", p.XrayAssetDir},
		{"Paths.SingboxBin", p.SingboxBin},
	}
	for _, c := range checks {
		if err := ValidateNoControlChars(c.name, c.val); err != nil {
			return err
		}
	}
	return nil
}

// RenderWorkerEnv formats the full worker.env contents for mihub-worker.
func RenderWorkerEnv(spec EnvSpec) string {
	p := spec.Paths.WithDefaults()
	wsPath := SanitizeSingleLine(strings.TrimSpace(spec.WSPath))
	if wsPath == "" {
		wsPath = "/ws"
	}
	s := SanitizeSingleLine
	rendered := fmt.Sprintf(`MIHUB_MASTER_URL=%s
MIHUB_WORKER_TOKEN=%s
MIHUB_WORKER_MODE=%s
MIHUB_WORKER_LISTEN=%s
MIHUB_WORKER_WS_PATH=%s
MIHUB_WORKER_TLS_CERT=%s
MIHUB_WORKER_TLS_KEY=%s
MIHUB_WORKER_TLS_DOMAIN=%s
MIHUB_WORKER_TLS_SELF_SIGNED=%t
MIHUB_PROXY=%s
MIHUB_TLS_INSECURE=%t
MIHUB_WORKER_ID=%s
MIHUB_WORKER_NAME=%s
MIHUB_WORKER_REGION=%s
MIHUB_PUBLIC_HOST=%s
MIHUB_XRAY_CONFIG=%s/xray-config.json
MIHUB_XRAY_BIN=%s
XRAY_LOCATION_ASSET=%s
MIHUB_SINGBOX_CONFIG=%s/singbox-config.json
MIHUB_SINGBOX_BIN=%s
MIHUB_CERTS_DIR=%s/certs
MIHUB_GITHUB_PROXY=%s
MIHUB_WORKER_DRY_RUN=%t
`, s(spec.MasterURL), s(spec.Token), s(spec.Mode), s(spec.ListenAddr), wsPath, s(spec.TLSCert), s(spec.TLSKey), s(spec.TLSDomain), spec.TLSSelfSigned, s(spec.ProxyURL), spec.TLSInsecure,
		s(spec.WorkerID), s(spec.WorkerName), s(spec.Region), s(spec.PublicHost),
		s(p.WorkerEtcDir), s(p.XrayBin), s(p.XrayAssetDir), s(p.WorkerEtcDir), s(p.SingboxBin), s(p.WorkerEtcDir),
		s(spec.GitHubProxy), spec.DryRun)
	if repo := s(strings.TrimSpace(spec.Repo)); repo != "" {
		rendered += fmt.Sprintf("MIHUB_REPO=%s\n", repo)
	}
	return rendered
}

// WriteWorkerEnvAtomic creates worker config directories (0700) and atomically writes worker.env (0600).
func WriteWorkerEnvAtomic(workerEtcDir, content string) error {
	if err := os.MkdirAll(workerEtcDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(workerEtcDir, 0o700); err != nil {
		return err
	}
	certsDir := filepath.Join(workerEtcDir, "certs")
	if err := os.MkdirAll(certsDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(certsDir, 0o700); err != nil {
		return err
	}

	envPath := filepath.Join(workerEtcDir, "worker.env")
	tmpPath := fmt.Sprintf("%s.tmp.%d", envPath, os.Getpid())
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, envPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// ReadEnvValue returns the raw value of key in an env-style file, with trailing \r stripped.
func ReadEnvValue(filePath, key string) string {
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()

	prefix := key + "="
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

// ReadEnvValueTrimmed reads key from filePath and trims surrounding whitespace.
func ReadEnvValueTrimmed(filePath, key string) string {
	return strings.TrimSpace(ReadEnvValue(filePath, key))
}

var preservedWorkerEnvKeys = map[string]bool{
	"GOGC":                     true,
	"GOMEMLIMIT":               true,
	"MIHUB_TELEMETRY_INTERVAL": true,
	"MIHUB_STATS_INTERVAL":     true,
	"MIHUB_LOG_LEVEL":          true,
	"MIHUB_LOG_FORMAT":         true,
	"MIHUB_LOG_DIR":            true,
	"MIHUB_PPROF_LISTEN":       true,
}

// MergePreservedWorkerEnv reads an existing worker.env file (if present) and appends any
// allowlisted runtime-tuning variables that are not already present in rendered.
func MergePreservedWorkerEnv(existingEnvPath, rendered string) string {
	if strings.TrimSpace(existingEnvPath) == "" {
		return rendered
	}
	f, err := os.Open(existingEnvPath)
	if err != nil {
		return rendered
	}
	defer func() { _ = f.Close() }()

	present := make(map[string]bool)
	for _, line := range strings.Split(rendered, "\n") {
		trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if eq := strings.IndexByte(trimmed, '='); eq > 0 {
			present[strings.TrimSpace(trimmed[:eq])] = true
		}
	}

	var extra []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eq])
		val := strings.TrimSpace(trimmed[eq+1:])
		if !preservedWorkerEnvKeys[key] || val == "" || present[key] {
			continue
		}
		present[key] = true
		extra = append(extra, key+"="+val)
	}
	if len(extra) == 0 {
		return rendered
	}
	out := rendered
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out + strings.Join(extra, "\n") + "\n"
}
