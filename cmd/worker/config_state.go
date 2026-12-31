package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/wkwbk/MiHub/internal/agent/protocol"
	"github.com/wkwbk/MiHub/internal/releaseutil"
)

const appliedStateFilename = ".mihub-applied-state.json"

type persistedAppliedState struct {
	ConfigHash        string                  `json:"configHash"`
	XrayHash          string                  `json:"xrayHash,omitempty"`
	SingboxHash       string                  `json:"singboxHash,omitempty"`
	PortHopping       []protocol.PortHopRule  `json:"portHopping,omitempty"`
	SniMux            []protocol.SniMuxConfig `json:"sniMux,omitempty"`
	SelfSignedDomains []string                `json:"selfSignedDomains,omitempty"`
	AppliedAt         time.Time               `json:"appliedAt"`
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func appliedStatePath(xrayConfigPath string) string {
	return filepath.Join(filepath.Dir(xrayConfigPath), appliedStateFilename)
}

func savePersistedAppliedState(statePath string, st persistedAppliedState) error {
	if statePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(statePath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return releaseutil.AtomicWriteFile(statePath, raw, 0o600)
}

func loadPersistedAppliedState(statePath string) (*persistedAppliedState, error) {
	raw, err := os.ReadFile(statePath)
	if err != nil {
		return nil, err
	}
	var st persistedAppliedState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}
