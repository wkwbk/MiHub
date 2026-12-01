package core_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wkwbk/MiSub-Go/internal/core"
)

type uriFixture struct {
	SchemaVersion     int              `json:"schemaVersion"`
	CaseCount         int              `json:"caseCount"`
	Cases             []uriCase        `json:"cases"`
	NonUriExtractions []extractionCase `json:"nonUriExtractions"`
	Ss2022Validation  []ss2022Case     `json:"ss2022Validation"`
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

type ss2022Case struct {
	ID               string          `json:"id"`
	Description      string          `json:"description"`
	Input            string          `json:"input"`
	ExpectedValidate json.RawMessage `json:"expectedValidate"`
	ExpectedFix      json.RawMessage `json:"expectedFix"`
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
				if s := core.NodeIRToURL(ir); s != "" {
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

			clashProxy := core.URLToClashProxy(tc.Input)
			gotClash := toJSONGeneric(t, clashProxy)
			wantClash := rawToGeneric(t, tc.Expected.ClashProxy)
			if !reflect.DeepEqual(gotClash, wantClash) {
				gotB, _ := json.MarshalIndent(gotClash, "", "  ")
				wantB, _ := json.MarshalIndent(wantClash, "", "  ")
				t.Errorf("clashProxy mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.ID, gotB, wantB)
			}
		})
	}

	// TS historical bug whitelist:
	// In TS packages/core/src/protocols/surge-parser.ts, `parseSurgeLine` matched `anytls=` via regex
	// before inspecting rhs `params[0]`, routing QuanX line
	// `anytls=any.example.com:443, password=anypass, sni=any.example.com, tag=QX-AnyTLS`
	// into `parseSurgeAnytls` and mangling it to `anytls://tag%3DQX-AnyTLS@password=anypass:sni=any.example.com#anytls`.
	// Go fixes `ParseSurgeLine` so QX lines route cleanly to `ParseQuantumultXLine` and emit the valid URI.
	extractionWhitelist := map[string][]string{
		"extract-quanx-ini": {
			"ss://YWVzLTI1Ni1nY206c2VjcmV0@ss.example.com:8388#QX-SS",
			"anytls://anypass@any.example.com:443?sni=any.example.com#QX-AnyTLS",
		},
	}

	for _, tc := range fixture.NonUriExtractions {
		t.Run("extract/"+tc.ID, func(t *testing.T) {
			got := core.ExtractValidNodes(tc.Input)
			want := tc.ExpectedURLs
			if wl, ok := extractionWhitelist[tc.ID]; ok {
				want = wl
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("extractUrls mismatch for %s:\ngot:  %#v\nwant: %#v", tc.ID, got, want)
			}
		})
	}

	for _, tc := range fixture.Ss2022Validation {
		t.Run("ss2022/"+tc.ID, func(t *testing.T) {
			val := core.ValidateSS2022Node(tc.Input)
			gotVal := toJSONGeneric(t, val)
			wantVal := rawToGeneric(t, tc.ExpectedValidate)
			if !reflect.DeepEqual(gotVal, wantVal) {
				gotB, _ := json.MarshalIndent(gotVal, "", "  ")
				wantB, _ := json.MarshalIndent(wantVal, "", "  ")
				t.Errorf("validateSS2022 mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.ID, gotB, wantB)
			}

			fix := core.FixSS2022Node(tc.Input)
			gotFix := toJSONGeneric(t, fix)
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
	if !core.IsLocalProxyURL("trojan://uuid@127.0.0.1:443#Local") {
		t.Fatal("expected 127.0.0.1 to be detected as local endpoint")
	}
	if core.IsLocalProxyURL("trojan://uuid@8.8.8.8:443#Remote") {
		t.Fatal("did not expect 8.8.8.8 to be detected as local endpoint")
	}
}
