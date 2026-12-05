package cli

import (
	"context"
	"fmt"
	"net/url"
	"os"
	osexec "os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func shareField(s string, n int) string {
	s = safe(s)
	if len(s) <= n {
		return s
	}
	s = s[:max(0, n-15)]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s + " [truncated]"
}

// shareSummary uses the current snapshot only. It never fetches more evidence.
func shareSummary(out Output, r model.Run) string {
	t := out.Target
	var b strings.Builder
	if out.Demo {
		fmt.Fprintln(&b, demoNotice)
	}
	fmt.Fprintf(&b, "Relay commit CI: %s | %s/%s\nCommit: %s", shareField(string(out.Verdict), 60), shareField(t.Owner, 120), shareField(t.Repo, 120), shareField(t.SHA, 80))
	if t.Branch != "" {
		fmt.Fprintf(&b, " (%s)", shareField(t.Branch, 120))
	}
	fmt.Fprintln(&b)
	if t.PRNumber > 0 {
		fmt.Fprintf(&b, "PR: #%d (exact HEAD)\n", t.PRNumber)
	}
	if r.ID != 0 {
		fmt.Fprintf(&b, "Run: %s #%d, attempt %d | %s\n", shareField(r.Workflow, 200), r.Number, r.Attempt, shareField(firstNonEmpty(r.Conclusion, r.Status), 60))
	}
	var ev *model.Evidence
	for i := range out.Evidence {
		if out.Evidence[i].RunID == r.ID {
			ev = &out.Evidence[i].Evidence
			break
		}
	}
	if ev != nil && ev.Primary != nil {
		p := ev.Primary
		fmt.Fprintf(&b, "Look here: %s > %s (step line %d)\n%s\n", shareField(p.Job, 200), shareField(p.StepName, 200), p.Line, shareField(p.Text, 1600))
		fmt.Fprintln(&b, "Evidence, not a proven root cause.")
	} else if r.ID != 0 {
		fmt.Fprintln(&b, "No primary failure evidence available in this snapshot.")
	}
	if ev != nil {
		fmt.Fprintf(&b, "Log coverage: %s\n", shareField(ev.Coverage, 80))
		for i, g := range ev.Limits {
			if i >= 3 {
				fmt.Fprintln(&b, "More log gaps omitted.")
				break
			}
			fmt.Fprintln(&b, "Missing logs:", shareField(g, 180))
		}
	}
	for i, n := range out.Limits {
		if i >= 2 {
			fmt.Fprintln(&b, "More limits omitted.")
			break
		}
		fmt.Fprintln(&b, "Limit:", shareField(n, 180))
	}
	for i, n := range out.Notes {
		if i >= 2 {
			fmt.Fprintln(&b, "More notes omitted.")
			break
		}
		fmt.Fprintln(&b, "Note:", shareField(n, 200))
	}
	if !out.Demo && r.URL != "" {
		u, e := url.Parse(r.URL)
		if e == nil && u.Scheme == "https" && u.User == nil && strings.EqualFold(u.Host, t.Host) {
			fmt.Fprintln(&b, "GitHub:", shareField(r.URL, 500))
		}
	}
	fmt.Fprintln(&b, "Review log text for sensitive information before sharing.")
	return b.String()
}
func firstShareRun(out Output) model.Run {
	rs := orderRuns(out.Runs)
	if len(rs) > 0 {
		return rs[0]
	}
	return model.Run{}
}

type shareViewState struct {
	text, status string
	scroll       int
	copying      bool
}
type copySummaryMsg struct {
	view *shareViewState
	err  error
}

func (m *tuiModel) openShare() {
	rs := m.runs()
	r := model.Run{}
	if m.selected >= 0 && m.selected < len(rs) {
		r = rs[m.selected]
	}
	m.sv = &shareViewState{text: shareSummary(m.data.out, r)}
}
func (m *tuiModel) updateShare(x tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	v := m.sv
	switch x.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "left", "backspace":
		m.sv = nil
	case "j", "down":
		v.scroll++
	case "k", "up":
		v.scroll = max(0, v.scroll-1)
	case "pgdown":
		v.scroll += max(1, m.height-5)
	case "pgup":
		v.scroll = max(0, v.scroll-max(1, m.height-5))
	case "enter", "y":
		if v.copying {
			return m, nil
		}
		v.copying = true
		v.status = "Copying…"
		copyFn := m.deps.CopyText
		if copyFn == nil {
			copyFn = copyClipboard
		}
		text := v.text
		return m, func() tea.Msg { return copySummaryMsg{v, copyFn(text)} }
	}
	return m, nil
}
func (m *tuiModel) shareView() tea.View {
	w, h := max(20, m.width), max(8, m.height)
	v := m.sv
	lines := strings.Split(ansi.Wrap(v.text, w-4, ""), "\n")
	available := max(1, h-5)
	v.scroll = min(v.scroll, max(0, len(lines)-available))
	end := min(len(lines), v.scroll+available)
	rows := []string{m.th.headerBar(w, m.th.badge(m.modeLabel("SHARE"), m.th.accent), "Preview before copying"), ""}
	for _, l := range lines[v.scroll:end] {
		rows = append(rows, "  "+l)
	}
	for len(rows) < h-3 {
		rows = append(rows, "")
	}
	status := v.status
	if status == "" {
		status = "No clipboard write yet. Fallback: gh relay --share (same target flags)."
	}
	rows = append(rows, ansi.Truncate("  "+safe(status), w, "…"), ansi.Truncate(m.th.keys([][2]string{{"enter/y", "copy"}, {"↑↓", "scroll"}, {"esc", "back"}, {"q", "quit"}}), w, "…"))
	return newAltView(strings.Join(rows, "\n"))
}

// No shell or OSC52 escape sequences. SSH sessions use the visible text fallback.
func copyClipboard(text string) error {
	return copyClipboardWith(text, runtime.GOOS, os.Getenv, osexec.LookPath, func(name string, args []string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c := osexec.CommandContext(ctx, name, args...)
		c.Stdin = strings.NewReader(text)
		return c.Run()
	})
}
func copyClipboardWith(text, platform string, env func(string) string, look func(string) (string, error), run func(string, []string) error) error {
	if env("SSH_CONNECTION") != "" || env("SSH_TTY") != "" || env("SSH_CLIENT") != "" {
		return fmt.Errorf("clipboard disabled over SSH; use gh relay --share")
	}
	var candidates [][]string
	switch platform {
	case "darwin":
		candidates = [][]string{{"pbcopy"}}
	case "windows":
		candidates = [][]string{{"clip.exe"}}
	default:
		if env("WAYLAND_DISPLAY") != "" {
			candidates = append(candidates, []string{"wl-copy"})
		}
		if env("DISPLAY") != "" {
			candidates = append(candidates, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
		}
	}
	for _, c := range candidates {
		p, e := look(c[0])
		if e != nil {
			continue
		}
		if e = run(p, c[1:]); e != nil {
			return fmt.Errorf("clipboard failed; use gh relay --share")
		}
		return nil
	}
	return fmt.Errorf("clipboard unavailable; use gh relay --share")
}
