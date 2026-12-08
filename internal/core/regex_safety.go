package core

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
)

const (
	userRegexMatchTimeout = 200 * time.Millisecond
	maxUserRegexCacheSize = 256
)

type userRegexCacheKey struct {
	pattern string
	opts    regexp2.RegexOptions
}

var (
	userRegexCacheMu sync.RWMutex
	userRegexCache   = make(map[userRegexCacheKey]*regexp2.Regexp)
)

var repeatBracedRe = regexp.MustCompile(`^\{(\d+)(?:,(\d*))?\}\??`)

func readRepeatingQuantifierEnd(pattern string, startIndex int) int {
	if startIndex >= len(pattern) {
		return -1
	}
	ch := pattern[startIndex]
	if ch == '+' || ch == '*' {
		if startIndex+1 < len(pattern) && pattern[startIndex+1] == '?' {
			return startIndex + 2
		}
		return startIndex + 1
	}
	if ch == '{' {
		m := repeatBracedRe.FindStringSubmatch(pattern[startIndex:])
		if m == nil {
			return -1
		}
		minVal, _ := strconv.Atoi(m[1])
		maxRaw := m[2]
		hasComma := strings.Contains(m[0], ",")
		var isMultiRepeat bool
		if !hasComma {
			isMultiRepeat = minVal > 1
		} else if maxRaw == "" {
			isMultiRepeat = true
		} else {
			maxVal, _ := strconv.Atoi(maxRaw)
			isMultiRepeat = maxVal > 1
		}
		if isMultiRepeat {
			return startIndex + len(m[0])
		}
	}
	return -1
}

// IsSafeUserRegexPattern validates user regex patterns against nested ReDoS quantifiers and syntax errors.
func IsSafeUserRegexPattern(pattern string, maxLength int) bool {
	if maxLength <= 0 {
		maxLength = 256
	}
	if pattern == "" || utf8.RuneCountInString(pattern) > maxLength {
		return false
	}
	type groupState struct {
		hasInnerQuantifier bool
		hasAlternation     bool
	}
	var stack []groupState
	inCharClass := false

	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		if ch == '\\' {
			i++
			continue
		}
		if inCharClass {
			if ch == ']' {
				inCharClass = false
			}
			continue
		}
		switch ch {
		case '[':
			inCharClass = true
		case '(':
			if len(stack) >= 16 {
				return false
			}
			stack = append(stack, groupState{})
		case '|':
			if len(stack) > 0 {
				stack[len(stack)-1].hasAlternation = true
			}
		case ')':
			if len(stack) == 0 {
				return false
			}
			closed := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			qEnd := readRepeatingQuantifierEnd(pattern, i+1)
			if qEnd != -1 {
				if closed.hasInnerQuantifier || closed.hasAlternation {
					return false
				}
				if len(stack) > 0 {
					stack[len(stack)-1].hasInnerQuantifier = true
				}
				i = qEnd - 1
			} else if closed.hasInnerQuantifier && len(stack) > 0 {
				stack[len(stack)-1].hasInnerQuantifier = true
			}
		case '+', '*', '{':
			if qEnd := readRepeatingQuantifierEnd(pattern, i); qEnd != -1 {
				if len(stack) > 0 {
					stack[len(stack)-1].hasInnerQuantifier = true
				}
				i = qEnd - 1
			}
		}
	}
	_, err := CompileUserRegex(pattern, "")
	return err == nil
}

// CompileUserRegex compiles a JS-compatible regex with mandatory MatchTimeout protection,
// caching compiled *regexp2.Regexp instances across validation, filters, renames, and DSL rules.
func CompileUserRegex(pattern, flags string) (*regexp2.Regexp, error) {
	opts := regexp2.RegexOptions(regexp2.ECMAScript)
	for _, r := range flags {
		switch r {
		case 'i', 'I':
			opts |= regexp2.IgnoreCase
		case 'm', 'M':
			opts |= regexp2.Multiline
		case 's', 'S':
			opts |= regexp2.Singleline
		}
	}
	key := userRegexCacheKey{pattern: pattern, opts: opts}

	userRegexCacheMu.RLock()
	if cached, ok := userRegexCache[key]; ok {
		userRegexCacheMu.RUnlock()
		return cached, nil
	}
	userRegexCacheMu.RUnlock()

	re, err := regexp2.Compile(pattern, opts)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = userRegexMatchTimeout

	userRegexCacheMu.Lock()
	if existing, ok := userRegexCache[key]; ok {
		userRegexCacheMu.Unlock()
		return existing, nil
	}
	if len(userRegexCache) >= maxUserRegexCacheSize {
		clear(userRegexCache)
	}
	userRegexCache[key] = re
	userRegexCacheMu.Unlock()
	return re, nil
}

// UserRegexMatch tests a user regex against input safely.
func UserRegexMatch(re *regexp2.Regexp, input string) bool {
	if re == nil {
		return false
	}
	ok, err := re.MatchString(input)
	return err == nil && ok
}

func userRegexReplaceCompiled(re *regexp2.Regexp, global bool, input, replacement string) (out string, groups map[string]string, ok bool) {
	if re == nil {
		return input, nil, false
	}
	if match, err := re.FindStringMatch(input); err == nil && match != nil {
		groups = make(map[string]string)
		for idx, g := range match.Groups() {
			if idx == 0 {
				continue
			}
			val := g.String()
			groups[strconv.Itoa(idx)] = val
			if g.Name != "" && g.Name != strconv.Itoa(idx) {
				groups[g.Name] = val
			}
		}
	}

	count := 1
	if global {
		count = -1
	}
	replaced, err := re.Replace(input, replacement, 0, count)
	if err != nil {
		return input, groups, false
	}
	return replaced, groups, true
}

// UserRegexReplace replaces matches using JS flags ('g' replaces all, otherwise first match).
func UserRegexReplace(pattern, flags, input, replacement string) (out string, groups map[string]string, ok bool) {
	flagsNoG := strings.ReplaceAll(strings.ReplaceAll(flags, "g", ""), "y", "")
	re, err := CompileUserRegex(pattern, flagsNoG)
	if err != nil {
		return input, nil, false
	}
	return userRegexReplaceCompiled(re, strings.ContainsRune(flags, 'g'), input, replacement)
}
