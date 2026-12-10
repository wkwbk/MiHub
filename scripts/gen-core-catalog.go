//go:build ignore

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wkwbk/MiHub/internal/agent/cores"
)

func main() {
	cat := cores.Catalog()
	payload := struct {
		Cores      []cores.CoreDescriptor               `json:"cores"`
		Presets    []cores.InboundPresetDescriptor      `json:"presets"`
		Transports map[string]cores.TransportDescriptor `json:"transports"`
	}{
		Cores:      cat.Cores,
		Presets:    cat.Presets,
		Transports: cat.Transports,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal core catalog: %v\n", err)
		os.Exit(1)
	}
	raw = append(raw, '\n')
	outPath := filepath.Join("web", "src", "components", "agents", "modals", "inbound-editor", "core-catalog.generated.json")
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (%d bytes)\n", outPath, len(raw))
}
