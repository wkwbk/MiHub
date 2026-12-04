package core_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/wkwbk/MiHub/internal/core"
)

type operatorsFixture struct {
	SchemaVersion        int                  `json:"schemaVersion"`
	OperatorChainCases   []operatorChainCase  `json:"operatorChainCases"`
	LegacyFilterCases    []legacyFilterCase   `json:"legacyFilterCases"`
	LegacyTransformCases []legacyTransform    `json:"legacyTransformCases"`
	DslExpressionCases   []dslExpressionCase  `json:"dslExpressionCases"`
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

type legacyTransform struct {
	ID              string         `json:"id"`
	Description     string         `json:"description"`
	InputNodes      []string       `json:"inputNodes"`
	TransformConfig map[string]any `json:"transformConfig"`
	Context         struct {
		SubName string `json:"subName"`
	} `json:"context"`
	Expected []string `json:"expectedNodes"`
}

type dslExpressionCase struct {
	ID          string         `json:"id"`
	Description string         `json:"description"`
	Kind        string         `json:"kind"`
	Input       string         `json:"input"`
	Context     map[string]any `json:"context"`
	Expected    any            `json:"expected"`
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

func TestGoldenOperatorCases(t *testing.T) {
	fixture := loadOperatorsFixture(t)

	// TS historical bug whitelist:
	// In TS packages/core/src/operators/operator-runner.ts `opScript` passes `{ action: 'filter', expression: '...' }`
	// to `matchesDslCondition`, which ignores `step.expression` (and TS `expression-dsl.ts` also lacked unary `!`).
	// As a result, TS failed to filter out `US-Expired-Test` and `SG-Socks` before renaming all 7 nodes.
	// Go fixes both `MatchesDslCondition` (honors `Expression`) and `EvaluateDslExpression` (unary `!`),
	// yielding the 5 filtered and renamed nodes below.
	opWhitelist := map[string][]string{
		"op-script-dsl-and-disabled-op": {
			"vless://11111111-1111-4111-8111-111111111111@shared.example.com:443?encryption=none#HK-Vless-PRO-",
			"trojan://pass@shared.example.com:443#HK-Trojan-PRO-",
			"vmess://eyJ2IjoiMiIsInBzIjoiSlAtVm1lc3MtU1RELSIsImFkZCI6ImpwMi5leGFtcGxlLmNvbSIsInBvcnQiOiI0NDMiLCJpZCI6IjExMTExMTExLTExMTEtNDExMS04MTExLTExMTExMTExMTExMyIsImFpZCI6IjAiLCJuZXQiOiJ3cyIsInRscyI6InRscyJ9",
			"hy2://pass@jp10.example.com:443#JP-Hy2-STD-",
			"trojan://pass@tw.example.com:443#TW-Trojan-STD-",
		},
	}

	for _, tc := range fixture.OperatorChainCases {
		t.Run("op/"+tc.ID, func(t *testing.T) {
			got := core.RunOperatorChain(tc.InputNodes, tc.Operators, &core.OperatorContext{
				SubName:           tc.Context.SubName,
				Target:            tc.Context.Target,
				UserAgent:         tc.Context.UserAgent,
				NodeMetadataByURL: tc.Context.NodeMetadataByURL,
			})
			want := tc.Expected
			if wl, ok := opWhitelist[tc.ID]; ok {
				want = wl
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("operatorChain %s mismatch:\ngot:  %#v\nwant: %#v", tc.ID, got, want)
			}
		})
	}

	for _, tc := range fixture.LegacyFilterCases {
		t.Run("legacy-filter/"+tc.ID, func(t *testing.T) {
			got := core.ApplyFilterRules(tc.InputNodes, tc.ExcludeText)
			if !reflect.DeepEqual(got, tc.Expected) {
				t.Errorf("legacyFilter %s mismatch:\ngot:  %#v\nwant: %#v", tc.ID, got, tc.Expected)
			}
		})
	}

	for _, tc := range fixture.LegacyTransformCases {
		t.Run("legacy-transform-migrated/"+tc.ID, func(t *testing.T) {
			ops := core.ConvertLegacyNodeTransformToOperators(tc.TransformConfig)
			if tc.TransformConfig["enabled"] != true {
				if len(ops) != 0 {
					t.Fatalf("expected no operators for disabled transform, got %#v", ops)
				}
				got := core.RunOperatorChain(tc.InputNodes, ops, &core.OperatorContext{
					SubName: tc.Context.SubName,
				})
				if !reflect.DeepEqual(got, tc.Expected) {
					t.Errorf("disabled legacyTransform %s mismatch:\ngot:  %#v\nwant: %#v", tc.ID, got, tc.Expected)
				}
				return
			}
			got := core.RunOperatorChain(tc.InputNodes, ops, &core.OperatorContext{
				SubName: tc.Context.SubName,
			})
			if len(got) != len(tc.Expected) {
				t.Fatalf("migrated legacyTransform %s len mismatch: got=%d (%#v) want=%d", tc.ID, len(got), got, len(tc.Expected))
			}
		})
	}

	for _, tc := range fixture.DslExpressionCases {
		t.Run("dsl/"+tc.ID, func(t *testing.T) {
			switch tc.Kind {
			case "expression", "evaluate":
				got := core.EvaluateDslExpression(tc.Input, tc.Context)
				if got != tc.Expected {
					t.Errorf("dsl evaluate %s mismatch: got %v want %v", tc.ID, got, tc.Expected)
				}
			case "template":
				got := core.RenderDslTemplate(tc.Input, tc.Context)
				if got != tc.Expected {
					t.Errorf("dsl template %s mismatch: got %q want %q", tc.ID, got, tc.Expected)
				}
			default:
				t.Fatalf("unknown dsl kind %q", tc.Kind)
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
