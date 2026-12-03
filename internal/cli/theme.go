package cli

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/model"
)

// theme is the single palette of the TUI. Colors adapt to a light or dark
// terminal background; Bubble Tea downsamples them to the terminal's color
// profile. Every state also has a glyph or a word, so NO_COLOR stays readable.
type theme struct {
	accent, fail, warn, ok, approve, info, muted, faint, text, onFill, bar, primaryBg, matchBg color.Color
}

func newTheme(dark bool) theme {
	ld := lipgloss.LightDark(dark)
	c := lipgloss.Color
	return theme{
		accent:    ld(c("#5A3FD9"), c("#B4A5FF")),
		fail:      ld(c("#C4302B"), c("#FF6E6E")),
		warn:      ld(c("#9A6200"), c("#F5C451")),
		ok:        ld(c("#1F7A3A"), c("#62D58F")),
		approve:   ld(c("#8A2BB0"), c("#D69BFF")),
		info:      ld(c("#0A62C4"), c("#74B9FF")),
		muted:     ld(c("#656A73"), c("#8D939D")),
		faint:     ld(c("#A3A8B0"), c("#545A64")),
		text:      ld(c("#1D2126"), c("#E8EAED")),
		onFill:    ld(c("#FFFFFF"), c("#16131F")),
		bar:       ld(c("#ECE8FB"), c("#221E33")),
		primaryBg: ld(c("#FCE3E2"), c("#3B1D23")),
		matchBg:   ld(c("#FFE27A"), c("#6A5200")),
	}
}

func (t theme) fg(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

func (t theme) verdictColor(v model.Verdict) color.Color {
	switch v {
	case model.VerdictFailed:
		return t.fail
	case model.VerdictPassed:
		return t.ok
	case model.VerdictRunning:
		return t.warn
	case model.VerdictNeedsApproval:
		return t.approve
	default:
		return t.muted
	}
}

// stateColor colors a run, job or step by its GitHub status and conclusion.
func (t theme) stateColor(status, conclusion string) color.Color {
	switch {
	case status != "" && status != "completed":
		return t.warn
	case conclusion == "success":
		return t.ok
	case conclusion == "action_required":
		return t.approve
	case conclusion == "skipped" || conclusion == "neutral" || conclusion == "cancelled" || conclusion == "":
		return t.muted
	default:
		return t.fail
	}
}

func stateGlyph(status, conclusion string) string {
	switch {
	case status != "" && status != "completed":
		return "●"
	case conclusion == "success":
		return "✓"
	case conclusion == "skipped" || conclusion == "neutral" || conclusion == "cancelled":
		return "–"
	case conclusion == "action_required":
		return "◇"
	case conclusion == "":
		return "○"
	default:
		return "✗"
	}
}

// badge is a filled label. Without color it still reads as bold text.
func (t theme) badge(label string, bg color.Color) string {
	return lipgloss.NewStyle().Bold(true).Foreground(t.onFill).Background(bg).Render(" " + label + " ")
}

// meter shows evidence strength as filled bars plus the word, so it is never
// mistaken for a probability and survives NO_COLOR.
func (t theme) meter(strength string) string {
	filled := map[string]int{"high": 3, "medium": 2, "low": 1}[strings.ToLower(strength)]
	on := lipgloss.NewStyle().Foreground(t.accent).Render(strings.Repeat("▮", filled))
	off := t.fg(t.faint).Render(strings.Repeat("▯", 3-filled))
	return on + off + " " + lipgloss.NewStyle().Bold(true).Foreground(t.accent).Render(strings.ToUpper(firstNonEmpty(strength, "unknown")))
}

// headerBar is the full-width top bar: brand, verdict badge, then context.
func (t theme) headerBar(width int, badge, meta string) string {
	bg := lipgloss.NewStyle().Background(t.bar)
	brand := lipgloss.NewStyle().Bold(true).Foreground(t.accent).Background(t.bar).Render(" ▰ RELAY ")
	s := brand + badge + bg.Render("  ") + lipgloss.NewStyle().Foreground(t.text).Background(t.bar).Render(meta)
	s = ansi.Truncate(s, width, "…")
	if pad := width - lipgloss.Width(s); pad > 0 {
		s += bg.Render(strings.Repeat(" ", pad))
	}
	return s
}

// rule is a section label followed by a faint line to the given width.
func (t theme) rule(width int, label string) string {
	head := lipgloss.NewStyle().Bold(true).Foreground(t.muted).Render(label)
	return head + " " + t.fg(t.faint).Render(strings.Repeat("─", max(0, width-lipgloss.Width(label)-1)))
}

// box draws body lines in a rounded border exactly width cells wide.
func (t theme) box(width int, border color.Color, body []string) []string {
	inner := max(4, width-4)
	padded := make([]string, len(body))
	for i, l := range body {
		l = ansi.Truncate(l, inner, "…")
		padded[i] = l + strings.Repeat(" ", max(0, inner-lipgloss.Width(l)))
	}
	out := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Padding(0, 1).Render(strings.Join(padded, "\n"))
	return strings.Split(out, "\n")
}

// spread puts right at the end of a line of the given width when it fits.
func spread(left, right string, width int) string {
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return left + "  " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

// keys renders footer hints as key/label pairs.
func (t theme) keys(pairs [][2]string) string {
	k := lipgloss.NewStyle().Bold(true).Foreground(t.accent)
	l := t.fg(t.muted)
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, k.Render(p[0])+" "+l.Render(p[1]))
	}
	return " " + strings.Join(parts, "   ")
}

// highlight marks case-insensitive matches of q in text. lower must be
// strings.ToLower(text); when lengths differ the text is returned unmarked.
func (t theme) highlight(text, lower, q string) string {
	lq := strings.ToLower(q)
	if lq == "" || len(lower) != len(text) {
		return text
	}
	st := lipgloss.NewStyle().Bold(true).Foreground(t.text).Background(t.matchBg)
	var b strings.Builder
	i := 0
	for {
		j := strings.Index(lower[i:], lq)
		if j < 0 {
			break
		}
		b.WriteString(text[i : i+j])
		b.WriteString(st.Render(text[i+j : i+j+len(lq)]))
		i += j + len(lq)
	}
	b.WriteString(text[i:])
	return b.String()
}
