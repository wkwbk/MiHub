package ctl

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

const (
	boxDivider      = "\x00__MIHUB_BOX_DIVIDER__\x00"
	defaultBoxWidth = 68
)

type serviceState int

const (
	stateNotInstalled serviceState = iota
	stateRunning
	stateStopped
)

func detectColorEnabled(out io.Writer, lookupEnv func(string) (string, bool)) bool {
	return detectColorEnabledWithTTY(isCharDevice(out), lookupEnv)
}

func detectColorEnabledWithTTY(isTTY bool, lookupEnv func(string) (string, bool)) bool {
	if !isTTY {
		return false
	}
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	if v, ok := lookupEnv("NO_COLOR"); ok && v != "" {
		return false
	}
	if term, ok := lookupEnv("TERM"); ok && strings.EqualFold(strings.TrimSpace(term), "dumb") {
		return false
	}
	return true
}

func detectUnicodeEnabled(lookupEnv func(string) (string, bool)) bool {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	if term, ok := lookupEnv("TERM"); ok && strings.EqualFold(strings.TrimSpace(term), "dumb") {
		return false
	}
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v, ok := lookupEnv(key); ok && strings.TrimSpace(v) != "" {
			lower := strings.ToLower(v)
			return strings.Contains(lower, "utf-8") || strings.Contains(lower, "utf8")
		}
	}
	return true
}

func (a *App) ansi(code string) string {
	if !a.ColorEnabled {
		return ""
	}
	return code
}

func (a *App) bold() string   { return a.ansi("\033[1m") }
func (a *App) dim() string    { return a.ansi("\033[2m") }
func (a *App) nc() string     { return a.ansi("\033[0m") }

func (a *App) wrapStyle(code, s string) string {
	if !a.ColorEnabled || s == "" || code == "" {
		return s
	}
	return code + s + "\033[0m"
}

func (a *App) styleBold(s string) string   { return a.wrapStyle("\033[1m", s) }
func (a *App) styleDim(s string) string    { return a.wrapStyle("\033[2m", s) }
func (a *App) styleGreen(s string) string  { return a.wrapStyle("\033[0;32m", s) }
func (a *App) styleRed(s string) string    { return a.wrapStyle("\033[0;31m", s) }
func (a *App) styleYellow(s string) string { return a.wrapStyle("\033[0;33m", s) }
func (a *App) styleCyan(s string) string   { return a.wrapStyle("\033[0;36m", s) }

func (a *App) logInfo(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	icon := ">"
	if a.UnicodeEnabled {
		icon = "▸"
	}
	fmt.Fprintf(a.Out, "%s %s\n", a.styleCyan(icon), msg)
}

func (a *App) logOK(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	icon := "+"
	if a.UnicodeEnabled {
		icon = "✓"
	}
	fmt.Fprintf(a.Out, "%s %s\n", a.styleGreen(icon), msg)
}

func (a *App) logWarn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(a.Out, "%s %s\n", a.styleYellow("!"), msg)
}

func (a *App) logErr(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	icon := "x"
	if a.UnicodeEnabled {
		icon = "✗"
	}
	fmt.Fprintf(a.ErrOut, "%s %s\n", a.styleRed(icon), msg)
}

// stripANSI removes CSI ANSI escape sequences (e.g. \x1b[0;32m) from s.
func stripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && s[j] >= 0x30 && s[j] <= 0x3f {
				j++
			}
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
				j++
			}
			if j < len(s) && s[j] >= 0x40 && s[j] <= 0x7e {
				i = j + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func runeDisplayWidth(r rune) int {
	if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
		return 0
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) ||
		(r >= 0x200B && r <= 0x200D) || (r >= 0xFE00 && r <= 0xFE0F) || r == 0xFEFF {
		return 0
	}
	if isWideRune(r) {
		return 2
	}
	return 1
}

func isWideRune(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2329 && r <= 0x232A) ||
		(r >= 0x2E80 && r <= 0x303E) ||
		(r >= 0x3040 && r <= 0x33FF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xA000 && r <= 0xA4CF) ||
		(r >= 0xA960 && r <= 0xA97F) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF01 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x1F300 && r <= 0x1F64F) ||
		(r >= 0x1F900 && r <= 0x1F9FF) ||
		(r >= 0x20000 && r <= 0x2FFFD) ||
		(r >= 0x30000 && r <= 0x3FFFD)
}

func displayWidth(s string) int {
	clean := stripANSI(s)
	w := 0
	for _, r := range clean {
		w += runeDisplayWidth(r)
	}
	return w
}

func padRight(s string, targetWidth int) string {
	w := displayWidth(s)
	if w >= targetWidth {
		return s
	}
	return s + strings.Repeat(" ", targetWidth-w)
}

func renderBox(width int, lines []string) string {
	return renderBoxWithStyle(width, lines, true, "", "")
}

func renderBoxWithStyle(width int, lines []string, unicodeBox bool, borderStart, borderEnd string) string {
	flat := make([]string, 0, len(lines))
	for _, l := range lines {
		if l == boxDivider {
			flat = append(flat, boxDivider)
			continue
		}
		l = strings.ReplaceAll(l, "\r\n", "\n")
		parts := strings.Split(l, "\n")
		flat = append(flat, parts...)
	}

	contentWidth := width - 6
	if contentWidth < 1 {
		contentWidth = 1
	}
	for _, l := range flat {
		if l == boxDivider {
			continue
		}
		if w := displayWidth(l); w > contentWidth {
			contentWidth = w
		}
	}

	tl, h, tr, v, ml, mr, bl, br := "+", "-", "+", "|", "+", "+", "+", "+"
	if unicodeBox {
		tl, h, tr, v, ml, mr, bl, br = "╭", "─", "╮", "│", "├", "┤", "╰", "╯"
	}

	paintBorder := func(s string) string {
		if borderStart == "" {
			return s
		}
		return borderStart + s + borderEnd
	}

	horiz := strings.Repeat(h, contentWidth+4)
	var b strings.Builder
	b.WriteString(paintBorder(tl + horiz + tr))
	b.WriteByte('\n')
	for _, l := range flat {
		if l == boxDivider {
			b.WriteString(paintBorder(ml + horiz + mr))
			b.WriteByte('\n')
			continue
		}
		pad := contentWidth - displayWidth(l)
		if pad < 0 {
			pad = 0
		}
		b.WriteString(paintBorder(v))
		b.WriteString("  ")
		b.WriteString(l)
		b.WriteString(strings.Repeat(" ", pad+2))
		b.WriteString(paintBorder(v))
		b.WriteByte('\n')
	}
	b.WriteString(paintBorder(bl + horiz + br))
	b.WriteByte('\n')
	return b.String()
}

func (a *App) box(width int, lines []string) string {
	return renderBoxWithStyle(width, lines, a.UnicodeEnabled, a.dim(), a.nc())
}

func (a *App) divider(width int) string {
	if width < 1 {
		width = 1
	}
	ch := "-"
	if a.UnicodeEnabled {
		ch = "─"
	}
	return a.styleDim(strings.Repeat(ch, width))
}

func (a *App) sectionHeader(title string) string {
	accent := "::"
	if a.UnicodeEnabled {
		accent = "▸"
	}
	return fmt.Sprintf("%s %s", a.styleCyan(accent), a.styleBold(title))
}

func (a *App) promptArrow() string {
	if a.UnicodeEnabled {
		return a.styleCyan("›")
	}
	return a.styleCyan(">")
}

func statusBadge(state serviceState) string {
	return statusBadgeStyled(state, false, true)
}

func statusBadgeStyled(state serviceState, color, unicodeGlyphs bool) string {
	dot := "*"
	emptyDot := "o"
	if unicodeGlyphs {
		dot = "●"
		emptyDot = "○"
	}

	var raw string
	var ansiCode string
	switch state {
	case stateRunning:
		raw = dot + " 运行中"
		ansiCode = "\033[0;32m"
	case stateStopped:
		raw = dot + " 已停止"
		ansiCode = "\033[0;31m"
	default:
		raw = emptyDot + " 未安装"
		ansiCode = "\033[2m"
	}
	if !color {
		return raw
	}
	return ansiCode + raw + "\033[0m"
}

func (a *App) statusBadge(state serviceState) string {
	return statusBadgeStyled(state, a.ColorEnabled, a.UnicodeEnabled)
}

// RenderInitCredentials prints the one-time initial Master credentials cleanly without wrapping long tokens.
func RenderInitCredentials(out io.Writer, dataDir, panelPath, adminPassword, subToken, workerToken string) {
	app := &App{
		Out:            out,
		ColorEnabled:   detectColorEnabled(out, os.LookupEnv),
		UnicodeEnabled: detectUnicodeEnabled(os.LookupEnv),
	}
	cleanPanel := "/" + strings.Trim(strings.TrimSpace(panelPath), "/")
	if cleanPanel == "/" {
		cleanPanel = "/panel"
	}
	loginPath := cleanPanel + "/login"
	okIcon := "+"
	if app.UnicodeEnabled {
		okIcon = "✓"
	}
	rule := app.divider(defaultBoxWidth)
	fmt.Fprintln(out, rule)
	fmt.Fprintf(out, "  %s  %s\n",
		app.styleGreen(okIcon+" MiHub Master 初始化完成"),
		app.styleDim("（以下初始凭据仅展示一次，请妥善保存）"))
	fmt.Fprintln(out, rule)
	fmt.Fprintf(out, "  %s : %s\n", app.styleDim("Data Dir          "), dataDir)
	fmt.Fprintf(out, "  %s : %s\n", app.styleDim("Panel Path        "), app.styleCyan(cleanPanel))
	fmt.Fprintf(out, "  %s : %s\n", app.styleDim("Login Path        "), app.styleCyan(loginPath))
	fmt.Fprintf(out, "  %s : %s\n", app.styleDim("Admin Password    "), app.styleBold(app.styleYellow(adminPassword)))
	fmt.Fprintf(out, "  %s : %s\n", app.styleDim("Subscription Token"), app.styleBold(subToken))
	fmt.Fprintf(out, "  %s : %s\n", app.styleDim("Worker Token      "), app.styleBold(workerToken))
	fmt.Fprintln(out, rule)
}
