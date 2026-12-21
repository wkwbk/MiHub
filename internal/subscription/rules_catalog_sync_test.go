package subscription

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFrontendVisualRulesCatalogMatchesBackend(t *testing.T) {
	payload := FrontendVisualRulesCatalog()
	wantBytes, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatalf("marshal expected visual rules catalog: %v", err)
	}
	want := string(wantBytes) + "\n"

	jsonPath := filepath.Join("..", "..", "web", "src", "core", "domain", "visual-rules-catalog.generated.json")
	gotBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read %s: %v (run `go run ./scripts/gen-visual-rules-catalog.go`)", jsonPath, err)
	}
	if string(gotBytes) != want {
		t.Fatalf("frontend visual-rules-catalog.generated.json is out of sync with Go subscription.FrontendVisualRulesCatalog(); run `go run ./scripts/gen-visual-rules-catalog.go`")
	}
}
