//go:build ignore

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wkwbk/MiHub/internal/repo"
)

func main() {
	payload := struct {
		ReservedPathRoots []string `json:"reservedPathRoots"`
	}{
		ReservedPathRoots: repo.ReservedPathRoots,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal reserved paths: %v\n", err)
		os.Exit(1)
	}
	raw = append(raw, '\n')
	outPath := filepath.Join("web", "src", "core", "domain", "reserved-paths.generated.json")
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (%d bytes)\n", outPath, len(raw))
}
