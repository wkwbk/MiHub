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

type operatorsFixture struct {
	SchemaVersion      int                 `json:"schemaVersion"`
	OperatorChainCases []operatorChainCase `json:"operatorChainCases"`
	LegacyFilterCases  []legacyFilterCase  `json:"legacyFilterCases"`
}

type operatorChainCase struct {
	ID          string              `json:"id"`
	Description string              `json:"description"`
	InputNodes  []string            `json:"inputNodes"`
	Operators   []core.OperatorRule `json:"operators"`
	Context     struct {
		SubName           string                    `json:"subName"`
		Target            string                    `json:"target"`
		UserAgent         string                    `json:"userAgent"`
		NodeMetadataByURL map[string]map[string]any `json:"nodeMetadataByUrl"`
	} `json:"context"`
	Expected []string `json:"expectedNodes"`
}

type legacyFilterCase struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	InputNodes  []string `json:"inputNodes"`
	ExcludeText string   `json:"excludeText"`
	Expected    []string `json:"expectedNodes"`
}

func loadOperatorsFixture(t *testing.T) operatorsFixture {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "golden", "operators.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden operators fixture: %v", err)
	}
	var f operatorsFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("unmarshal golden operators fixture: %v", err)
	}
	return f
}

func irsToSourceURLs(irs []*core.NodeIR) []string {
	out := make([]string, 0, len(irs))
	for _, ir := range irs {
		if ir != nil {
			out = append(out, ir.SourceURL)
		}
	}
	return out
}

func TestGoldenOperatorCases(t *testing.T) {
	fixture := loadOperatorsFixture(t)

	for _, tc := range fixture.OperatorChainCases {
		t.Run("op/"+tc.ID, func(t *testing.T) {
			irs := core.ExtractNodeIRs(strings.Join(tc.InputNodes, "\n"))
			gotIRs := core.RunOperatorChainIR(irs, tc.Operators, &core.OperatorContext{
				SubName:           tc.Context.SubName,
				Target:            tc.Context.Target,
				UserAgent:         tc.Context.UserAgent,
				NodeMetadataByURL: tc.Context.NodeMetadataByURL,
			})
			got := irsToSourceURLs(gotIRs)
			if !reflect.DeepEqual(got, tc.Expected) {
				t.Errorf("operatorChain %s mismatch:\ngot:  %#v\nwant: %#v", tc.ID, got, tc.Expected)
			}
		})
	}

	for _, tc := range fixture.LegacyFilterCases {
		t.Run("filter-rules/"+tc.ID, func(t *testing.T) {
			irs := core.ExtractNodeIRs(strings.Join(tc.InputNodes, "\n"))
			got := irsToSourceURLs(core.ApplyFilterRulesIR(irs, tc.ExcludeText))
			if !reflect.DeepEqual(got, tc.Expected) {
				t.Errorf("filterRules %s mismatch:\ngot:  %#v\nwant: %#v", tc.ID, got, tc.Expected)
			}
		})
	}
}

func TestSafeRegexRejection(t *testing.T) {
	if core.IsSafeUserRegexPattern("(a+)+$", 256) {
		t.Fatal("expected nested quantifier ReDoS pattern to be rejected")
	}
	if core.IsSafeUserRegexPattern("(a|b)+$", 256) {
		t.Fatal("expected alternation quantified group ReDoS pattern to be rejected")
	}
	if !core.IsSafeUserRegexPattern("^HK[-_ ]?\\d+$", 256) {
		t.Fatal("expected safe pattern to be accepted")
	}
}
