package core_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

type uriFixture struct {
	SchemaVersion     int              `json:"schemaVersion"`
	CaseCount         int              `json:"caseCount"`
	Cases             []uriCase        `json:"cases"`
	NonUriExtractions []extractionCase `json:"nonUriExtractions"`
	Ss2022Validation  []ss2022Case     `json:"ss2022Validation"`
}

type ss2022Case struct {
	ID               string          `json:"id"`
	Description      string          `json:"description"`
	Input            string          `json:"input"`
	ExpectedValidate json.RawMessage `json:"expectedValidate"`
	ExpectedFix      json.RawMessage `json:"expectedFix"`
}

type uriCase struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Protocol    string `json:"protocol"`
	Input       string `json:"input"`
	Expected    struct {
		ParsedIR      json.RawMessage `json:"parsedIR"`
		SerializedURL *string         `json:"serializedUrl"`
		ClashProxy    json.RawMessage `json:"clashProxy"`
	} `json:"expected"`
}

type extractionCase struct {
	ID           string   `json:"id"`
	Description  string   `json:"description"`
	Format       string   `json:"format"`
	Input        string   `json:"input"`
	ExpectedURLs []string `json:"expectedUrls"`
}

func loadURIFixture(t *testing.T) uriFixture {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "golden", "uri-parse-serialize.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden uri fixture: %v", err)
	}
	var f uriFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("unmarshal golden uri fixture: %v", err)
	}
	return f
}

func toJSONGeneric(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	return out
}

func rawToGeneric(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("json.Unmarshal raw failed: %v", err)
	}
	return out
}

func TestGoldenURICases(t *testing.T) {
	fixture := loadURIFixture(t)
	totalCases := len(fixture.Cases) + len(fixture.NonUriExtractions) + len(fixture.Ss2022Validation)
	if totalCases != fixture.CaseCount {
		t.Fatalf("fixture totalCases=%d want caseCount=%d", totalCases, fixture.CaseCount)
	}

	for _, tc := range fixture.Cases {
		t.Run("uri/"+tc.ID, func(t *testing.T) {
			ir := core.ParseURLToNodeIR(tc.Input, core.ParseNodeIROptions{ExtractMetadata: true})
			gotIR := toJSONGeneric(t, ir)
			wantIR := rawToGeneric(t, tc.Expected.ParsedIR)
			if !reflect.DeepEqual(gotIR, wantIR) {
				gotB, _ := json.MarshalIndent(gotIR, "", "  ")
				wantB, _ := json.MarshalIndent(wantIR, "", "  ")
				t.Errorf("parsedIR mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.ID, gotB, wantB)
			}

			var gotSerialized *string
			if ir != nil {
				if s := core.SerializeNodeIRToURL(ir); s != "" {
					gotSerialized = &s
				}
			}
			if !reflect.DeepEqual(gotSerialized, tc.Expected.SerializedURL) {
				var gStr, wStr string
				if gotSerialized != nil {
					gStr = *gotSerialized
				}
				if tc.Expected.SerializedURL != nil {
					wStr = *tc.Expected.SerializedURL
				}
				t.Errorf("serializedUrl mismatch for %s:\ngot:  %q\nwant: %q", tc.ID, gStr, wStr)
			}

			var clashProxy map[string]any
			lowerInput := strings.ToLower(strings.TrimSpace(tc.Input))
			if !strings.HasPrefix(lowerInput, "naive+") && !strings.HasPrefix(lowerInput, "hysteria://") {
				validateFalse := false
				clashIR := core.ParseURLToNodeIR(tc.Input, core.ParseNodeIROptions{Validate: &validateFalse})
				if clashIR != nil {
					clashProxy = core.NodeIRToClashProxy(clashIR, core.ClashProxyOptions{})
				}
			}
			gotClash := toJSONGeneric(t, clashProxy)
			wantClash := rawToGeneric(t, tc.Expected.ClashProxy)
			if !reflect.DeepEqual(gotClash, wantClash) {
				gotB, _ := json.MarshalIndent(gotClash, "", "  ")
				wantB, _ := json.MarshalIndent(wantClash, "", "  ")
				t.Errorf("clashProxy mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.ID, gotB, wantB)
			}
		})
	}

	for _, tc := range fixture.NonUriExtractions {
		t.Run("extract/"+tc.ID, func(t *testing.T) {
			got := core.ExtractValidNodes(tc.Input)
			if !reflect.DeepEqual(got, tc.ExpectedURLs) {
				t.Errorf("extractUrls mismatch for %s:\ngot:  %#v\nwant: %#v", tc.ID, got, tc.ExpectedURLs)
			}
		})
	}

	for _, tc := range fixture.Ss2022Validation {
		t.Run("ss2022/"+tc.ID, func(t *testing.T) {
			gotVal := toJSONGeneric(t, core.ValidateSS2022Node(tc.Input))
			wantVal := rawToGeneric(t, tc.ExpectedValidate)
			if !reflect.DeepEqual(gotVal, wantVal) {
				gotB, _ := json.MarshalIndent(gotVal, "", "  ")
				wantB, _ := json.MarshalIndent(wantVal, "", "  ")
				t.Errorf("validateSS2022 mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.ID, gotB, wantB)
			}

			gotFix := toJSONGeneric(t, core.FixSS2022Node(tc.Input))
			wantFix := rawToGeneric(t, tc.ExpectedFix)
			if !reflect.DeepEqual(gotFix, wantFix) {
				gotB, _ := json.MarshalIndent(gotFix, "", "  ")
				wantB, _ := json.MarshalIndent(wantFix, "", "  ")
				t.Errorf("fixSS2022 mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.ID, gotB, wantB)
			}
		})
	}
}

func TestCleanerAndEncodingHelpers(t *testing.T) {
	cleaned := core.CleanNodeURLsText("trojan://user%3Apass@example.com:443#Node\nvmess://eyJwcCI6MX0=")
	want := "trojan://user:pass@example.com:443#Node\nvmess://eyJwcCI6MX0="
	if cleaned != want {
		t.Fatalf("CleanNodeURLsText mismatch: got %q want %q", cleaned, want)
	}
}
