package repo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestFrontendReservedPathsMatchesBackend(t *testing.T) {
	expectedPayload := struct {
		ReservedPathRoots []string `json:"reservedPathRoots"`
	}{
		ReservedPathRoots: ReservedPathRoots,
	}
	wantBytes, err := json.MarshalIndent(expectedPayload, "", "  ")
	if err != nil {
		t.Fatalf("marshal expected reserved paths: %v", err)
	}
	want := string(wantBytes) + "\n"

	jsonPath := filepath.Join("..", "..", "web", "src", "core", "domain", "reserved-paths.generated.json")
	gotBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read %s: %v (run `go run ./scripts/gen-reserved-paths.go`)", jsonPath, err)
	}
	if string(gotBytes) != want {
		t.Fatalf("frontend reserved-paths.generated.json is out of sync with Go repo.ReservedPathRoots; run `go run ./scripts/gen-reserved-paths.go`")
	}
}
