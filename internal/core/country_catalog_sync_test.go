package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFrontendGeoCatalogMatchesBackend(t *testing.T) {
	payload := FrontendGeoCatalog()
	for i, entry := range payload.Countries {
		if entry.Code == "" || entry.Zh == "" {
			t.Fatalf("CountryCatalogEntries[%d] has empty code or zh: %+v", i, entry)
		}
		hasValidCode := len(entry.Code) == 2 &&
			entry.Code[0] >= 'A' && entry.Code[0] <= 'Z' &&
			entry.Code[1] >= 'A' && entry.Code[1] <= 'Z'
		if RegionEmoji[entry.Zh] == "" && !hasValidCode {
			t.Fatalf("CountryCatalogEntries[%d] (%s / %s) missing RegionEmoji and valid 2-letter ISO code", i, entry.Code, entry.Zh)
		}
	}

	wantBytes, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatalf("marshal expected geo catalog: %v", err)
	}
	want := string(wantBytes) + "\n"

	jsonPath := filepath.Join("..", "..", "web", "src", "core", "node", "geo-catalog.generated.json")
	gotBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read %s: %v (run `go run ./scripts/gen-geo-catalog.go`)", jsonPath, err)
	}
	if string(gotBytes) != want {
		t.Fatalf("frontend geo-catalog.generated.json is out of sync with Go core.FrontendGeoCatalog(); run `go run ./scripts/gen-geo-catalog.go`")
	}
}
