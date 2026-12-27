//go:build ignore

package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/wkwbk/MiHub/internal/api"
)

func main() {
	raw, err := api.ExternalAPIOpenAPIJSON()
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate external OpenAPI JSON: %v\n", err)
		os.Exit(1)
	}
	outPath := filepath.Join("docs", "api", "external-openapi.json")
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", outPath, err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (%d bytes)\n", outPath, len(raw))
}
