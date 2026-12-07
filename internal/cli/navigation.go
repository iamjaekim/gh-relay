package cli

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/model"
)

// Navigation is the same on every screen: arrows move, enter opens, esc or
// left goes back, ? lists every key, q quits. Letter shortcuts stay as
// accelerators for people who already know them.

// allJobs returns the selected run's complete job list in display order.
func (m *tuiModel) allJobs() []model.Job {
	rs := m.runs()
	if m.selected >= len(rs) {
		return nil
	}
	d, ok := m.data.details[rs[m.selected].ID]
	if !ok {
		return nil
	}
	return orderJobs(d.Jobs)
}

func jobHasFailureLog(j model.Job) bool {
	return j.Status != "completed" || failedJob(j)
}

func (m *tuiModel) selectRun(dir int) tea.Cmd {
	n := len(m.data.out.Runs)
	next := m.selected + dir
	if next < 0 || next >= n {
		return nil
	}
	m.rememberJobFocus()
	m.selected = next
	m.scroll = 0
	m.jobSearch = false
	m.restoreJobFocus()
	return m.loadSelectionIfNeeded()
}

func (m *tuiModel) moveFocus(dir int) {
	jobs := m.focusJobs()
	next := m.focus + dir
	if len(jobs) == 0 || next < 0 || next >= len(jobs) {
		// Nothing further to focus: scroll instead so the key never feels dead.
		m.scroll = min(m.maxScroll, max(0, m.scroll+dir))
		return
	}
	m.focus = next
	m.rememberJobFocus()
	m.followFocus = true
}

// openFocused opens the log of the focused job, or explains why it cannot.
func (m *tuiModel) openFocused() tea.Cmd {
	rs := m.runs()
	if m.selected >= len(rs) {
		m.flash = "No run on this commit to open."
		return nil
	}
	jobs := m.focusJobs()
	if len(jobs) == 0 {
		if len(m.allJobs()) > 0 {
			m.flash = "No matching job. Press s to search, Esc to clear, or f to change the filter."
			return nil
		}
		if m.logsAvailable(rs[m.selected]) {
			return m.openLogView(false)
		}
		m.flash = "This run has no failure log to open."
		return nil
	}
	j := jobs[min(m.focus, len(jobs)-1)]
	if !jobHasFailureLog(j) {
		m.flash = safe(j.Name) + " passed, so there is no failure log."
		if !m.opts.demo {
			m.flash += " Press o to open the run on GitHub."
		}
		return nil
	}
	cmd := m.openLogView(false)
	if m.lv != nil {
		m.lv.jobID = j.ID
		if _, ok := m.logs[m.lv.runID]; ok && cmd == nil {
			m.lv.positioned = false
			m.positionAtPrimary()
		}
	}
	return cmd
}

func (m *tuiModel) updateOverview(x tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch x.String() {
	case "d":
		m.details = !m.details
		m.scroll = 0
		m.followFocus = true
	case "y":
		m.openShare()
		return m, nil
	case "q", "ctrl+c":
		return m, tea.Quit
	case "down", "j":
		m.moveFocus(1)
	case "up", "k":
		m.moveFocus(-1)
	case "right", "]", "tab":
		return m, m.selectRun(1)
	case "left", "[", "shift+tab":
		return m, m.selectRun(-1)
	case "enter":
		return m, m.openFocused()
	case "pgdown", "space":
		m.scroll = min(m.maxScroll, m.scroll+max(1, m.height-5))
	case "pgup":
		m.scroll = max(0, m.scroll-max(1, m.height-5))
	case "home", "g":
		m.scroll = 0
	case "end", "G":
		m.scroll = m.maxScroll
	case "f":
		m.toggleJobFilter()
	case "s":
		if v := m.jobView(); v != nil {
			m.jobSearch = true
			m.jobQueryBefore = v.query
			m.jobSearchKey = jobViewKey(m.data.out.Target, m.runs()[m.selected])
			m.followFocus = true
		}
	case "l":
		return m, m.openLogView(false)
	case "/":
		return m, m.openLogView(true)
	case "c":
		r := m.runs()
		if m.selected < len(r) && m.rangeAvailable(r[m.selected]) {
			m.rv = &rangeViewState{runID: r[m.selected].ID}
		} else {
			m.flash = "No compared commit range for this run yet."
		}
	case "o":
		r := m.runs()
		if !m.opts.demo && m.selected < len(r) && r[m.selected].ID > 0 {
			return m, m.open(m.data.out.Target, r[m.selected])
		}
	case "esc":
		if v := m.jobView(); v != nil && v.query != "" {
			m.changeJobQuery("")
		} else if m.details {
			m.details = false
			m.scroll = 0
		} else {
			m.flash = "Press q to quit."
		}
	}
	return m, nil
}

func (m *tuiModel) updateHelp(x tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch x.String() {
	case "ctrl+c", "q":
		return m, tea.Quit
	case "esc", "?", "backspace", "left", "enter":
		m.help = false
	}
	return m, nil
}

var helpRows = [][3]string{
	{"", "FIRST SCREEN", ""},
	{"↑ ↓", "j k", "move between jobs"},
	{"d", "", "show or hide run details"},
	{"enter", "", "open the highlighted job's log"},
	{"← →", "[ ]", "switch run on this commit"},
	{"f", "", "toggle failed / all jobs"},
	{"s", "", "find job by name (esc clears)"},
	{"y", "", "preview share summary; enter copies"},
	{"l", "", "open logs at the evidence line"},
	{"/", "", "search the logs"},
	{"c", "", "show the compared commit range"},
	{"o", "", "open the run on GitHub"},
	{"pgup pgdn", "", "scroll"},
	{"", "LOGS", ""},
	{"↑ ↓", "j k", "scroll"},
	{"/", "", "type to search, then ↓ or enter"},
	{"n", "N", "next / previous match"},
	{"tab", "", "next job's log"},
	{"e", "", "back to the evidence line"},
	{"", "ANYWHERE", ""},
	{"esc ←", "", "back"},
	{"?", "", "this help"},
	{"q", "", "quit"},
}

func (m *tuiModel) helpView() tea.View {
	th := m.th
	w, h := max(20, m.width), max(6, m.height)
	key := lipgloss.NewStyle().Bold(true).Foreground(th.accent)
	muted := th.fg(th.muted)
	lines := []string{th.headerBar(w, th.badge(m.modeLabel("KEYS"), th.accent), ""), ""}
	for _, r := range helpRows {
		if r[0] == "" {
			if len(lines) > 2 {
				lines = append(lines, "")
			}
			lines = append(lines, "  "+lipgloss.NewStyle().Bold(true).Render(r[1]))
			continue
		}
		k := key.Render(r[0])
		if r[1] != "" {
			k += muted.Render(" / " + r[1])
		}
		lines = append(lines, "  "+k+strings.Repeat(" ", max(1, 18-lipgloss.Width(k)))+r[2])
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], w, "…")
	}
	if len(lines) > h-1 {
		lines = lines[:h-1]
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, ansi.Truncate(th.keys([][2]string{{"esc", "close"}, {"q", "quit"}}), w, "…"))
	return newAltView(strings.Join(lines, "\n"))
}
