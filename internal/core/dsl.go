package core

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	dslIdentRe      = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	dslStringRe     = regexp.MustCompile(`^(?:'([^'\\]*(?:\\.[^'\\]*)*)'|"([^"\\]*(?:\\.[^"\\]*)*)")$`)
	dslNumberRe     = regexp.MustCompile(`^-?\d+(?:\.\d+)?$`)
	dslCallRe       = regexp.MustCompile(`(?s)^([a-zA-Z_][a-zA-Z0-9_]*)\((.*)\)$`)
	dslOrSplitRe    = regexp.MustCompile(`\s+\|\|\s+`)
	dslAndSplitRe   = regexp.MustCompile(`\s+&&\s+`)
	dslCompRe       = regexp.MustCompile(`(?s)^(.+?)\s*(===|!==|>=|<=|>|<)\s*(.+)$`)
	dslTemplateRe   = regexp.MustCompile(`\{([^{}]+)\}`)
	dslUnescRe      = regexp.MustCompile(`\\(['"\\nrt])`)
	blockedDslKeys  = map[string]bool{
		"constructor":    true,
		"__proto__":      true,
		"prototype":      true,
		"toString":       true,
		"valueOf":        true,
		"hasOwnProperty": true,
	}
)

func unquoteDSL(raw string) string {
	text := strings.TrimSpace(raw)
	m := dslStringRe.FindStringSubmatch(text)
	if m == nil {
		return text
	}
	inner := m[1]
	if inner == "" && m[2] != "" {
		inner = m[2]
	}
	return dslUnescRe.ReplaceAllStringFunc(inner, func(s string) string {
		if len(s) < 2 {
			return s
		}
		switch s[1] {
		case 'n':
			return "\n"
		case 'r':
			return "\r"
		case 't':
			return "\t"
		default:
			return s[1:]
		}
	})
}

func splitDSLArgs(input string) []string {
	var args []string
	var cur strings.Builder
	var quote byte
	escaped := false
	depth := 0
	for i := 0; i < len(input); i++ {
		ch := input[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if quote != 0 {
			cur.WriteByte(ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			cur.WriteByte(ch)
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' && depth > 0 {
			depth--
		} else if ch == ',' && depth == 0 {
			args = append(args, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if strings.TrimSpace(cur.String()) != "" || input == "" {
		args = append(args, strings.TrimSpace(cur.String()))
	}
	return args
}

func getDSLField(ctx map[string]any, name string) any {
	if !dslIdentRe.MatchString(name) || blockedDslKeys[name] {
		return ""
	}
	if v, ok := ctx[name]; ok {
		return v
	}
	return ""
}

func dslTitle(v any) string {
	s := anyToString(v)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func dslMatch(val, pattern, flags any) bool {
	pat := anyToString(pattern)
	fl := anyToString(flags)
	if fl == "" {
		fl = "i"
	}
	re, err := CompileUserRegex(pat, fl)
	if err != nil {
		return false
	}
	return UserRegexMatch(re, anyToString(val))
}

func dslReplace(val, pattern, replacement, flags any) string {
	src := anyToString(val)
	pat := anyToString(pattern)
	rep := anyToString(replacement)
	fl := anyToString(flags)
	if fl == "" {
		fl = "g"
	}
	out, _, ok := UserRegexReplace(pat, fl, src, rep)
	if !ok {
		return src
	}
	return out
}

func isTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch tv := v.(type) {
	case bool:
		return tv
	case string:
		return tv != ""
	case int:
		return tv != 0
	case int64:
		return tv != 0
	case float64:
		return tv != 0
	}
	return true
}

func evalDSLValue(expr string, ctx map[string]any) any {
	text := strings.TrimSpace(expr)
	if text == "" {
		return ""
	}
	if dslStringRe.MatchString(text) {
		return unquoteDSL(text)
	}
	if dslNumberRe.MatchString(text) {
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return f
		}
	}
	switch text {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if m := dslCallRe.FindStringSubmatch(text); m != nil {
		fn := m[1]
		rawArgs := splitDSLArgs(m[2])
		args := make([]any, len(rawArgs))
		for i, a := range rawArgs {
			args[i] = evalDSLValue(a, ctx)
		}
		argAt := func(i int) any {
			if i < len(args) {
				return args[i]
			}
			return nil
		}
		switch fn {
		case "upper":
			return strings.ToUpper(anyToString(argAt(0)))
		case "lower":
			return strings.ToLower(anyToString(argAt(0)))
		case "title":
			return dslTitle(argAt(0))
		case "trim":
			return strings.TrimSpace(anyToString(argAt(0)))
		case "replace":
			return dslReplace(argAt(0), argAt(1), argAt(2), argAt(3))
		case "contains":
			return strings.Contains(strings.ToLower(anyToString(argAt(0))), strings.ToLower(anyToString(argAt(1))))
		case "match":
			fl := argAt(2)
			if fl == nil || anyToString(fl) == "" {
				fl = "i"
			}
			return dslMatch(argAt(0), argAt(1), fl)
		case "fallback":
			for _, v := range args {
				if v != nil && strings.TrimSpace(anyToString(v)) != "" {
					return v
				}
			}
			return ""
		case "pick":
			if isTruthy(argAt(0)) {
				return argAt(1)
			}
			if len(args) > 2 && args[2] != nil {
				return args[2]
			}
			return ""
		default:
			return ""
		}
	}
	return getDSLField(ctx, text)
}

// EvaluateDslExpression evaluates DSL filter/predicate expressions with OR, AND, unary `!`, and comparisons.
func EvaluateDslExpression(expression string, ctx map[string]any) bool {
	expr := strings.TrimSpace(expression)
	if expr == "" {
		return true
	}
	if ctx == nil {
		ctx = map[string]any{}
	}

	if orParts := dslOrSplitRe.Split(expr, -1); len(orParts) > 1 {
		for _, part := range orParts {
			if EvaluateDslExpression(part, ctx) {
				return true
			}
		}
		return false
	}
	if andParts := dslAndSplitRe.Split(expr, -1); len(andParts) > 1 {
		for _, part := range andParts {
			if !EvaluateDslExpression(part, ctx) {
				return false
			}
		}
		return true
	}

	if strings.HasPrefix(expr, "!") && !strings.HasPrefix(expr, "!=") {
		return !EvaluateDslExpression(expr[1:], ctx)
	}

	if m := dslCompRe.FindStringSubmatch(expr); m != nil {
		left := evalDSLValue(m[1], ctx)
		op := m[2]
		right := evalDSLValue(m[3], ctx)
		switch op {
		case "===":
			return anyToString(left) == anyToString(right)
		case "!==":
			return anyToString(left) != anyToString(right)
		case ">=", "<=", ">", "<":
			ln, okL := anyToFiniteFloat(left)
			rn, okR := anyToFiniteFloat(right)
			if !okL || !okR {
				return false
			}
			switch op {
			case ">=":
				return ln >= rn
			case "<=":
				return ln <= rn
			case ">":
				return ln > rn
			case "<":
				return ln < rn
			}
		}
		return false
	}

	return isTruthy(evalDSLValue(expr, ctx))
}

// RenderDslTemplate expands `{expr}` placeholders via the restricted DSL evaluator.
func RenderDslTemplate(template string, ctx map[string]any) string {
	if ctx == nil {
		ctx = map[string]any{}
	}
	out := dslTemplateRe.ReplaceAllStringFunc(template, func(full string) string {
		inner := full[1 : len(full)-1]
		val := evalDSLValue(inner, ctx)
		if val == nil {
			return ""
		}
		return anyToString(val)
	})
	return strings.TrimSpace(out)
}

// DslCondition defines a structured or string DSL filter step.
type DslCondition struct {
	Expression string `json:"expression,omitempty"`
	Field      string `json:"field,omitempty"`
	Value      any    `json:"value,omitempty"`
	Op         string `json:"op,omitempty"`
	Flags      string `json:"flags,omitempty"`
}

// MatchesDslCondition evaluates either a direct DSL expression (fixing the TS opScript bypass bug)
// or a structured field/op/value condition.
func MatchesDslCondition(record map[string]any, cond DslCondition) bool {
	if record == nil {
		record = map[string]any{}
	}
	if strings.TrimSpace(cond.Expression) != "" {
		return EvaluateDslExpression(cond.Expression, record)
	}
	field := cond.Field
	if field == "" {
		field = "name"
	}
	actual := getDSLField(record, field)
	op := strings.ToLower(cond.Op)
	if op == "" {
		op = "contains"
	}
	switch op {
	case "eq", "equals":
		return anyToString(actual) == anyToString(cond.Value)
	case "ne", "not_equals":
		return anyToString(actual) != anyToString(cond.Value)
	case "contains":
		return strings.Contains(strings.ToLower(anyToString(actual)), strings.ToLower(anyToString(cond.Value)))
	case "not_contains":
		return !strings.Contains(strings.ToLower(anyToString(actual)), strings.ToLower(anyToString(cond.Value)))
	case "match", "regex":
		fl := cond.Flags
		if fl == "" {
			fl = "i"
		}
		return dslMatch(actual, cond.Value, fl)
	case "in":
		actualStr := anyToString(actual)
		switch arr := cond.Value.(type) {
		case []string:
			for _, item := range arr {
				if item == actualStr {
					return true
				}
			}
		case []any:
			for _, item := range arr {
				if anyToString(item) == actualStr {
					return true
				}
			}
		}
		return false
	default:
		return false
	}
}
