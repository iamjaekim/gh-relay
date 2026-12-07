package cli

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/model"
)

const runsPanelWidth = 30

func (m *tuiModel) View() tea.View {
	if m.sv != nil {
		return m.shareView()
	}
	if m.help {
		return m.helpView()
	}
	if m.rv != nil {
		return m.rangeView()
	}
	if m.lv != nil {
		return m.logView()
	}
	if m.loaded && !(m.err != "" && m.data.out.Target.Repo == "") && !m.details {
		return m.simpleView()
	}
	th := m.th
	fullWidth := m.width
	if fullWidth < 1 {
		fullWidth = 80
	}
	height := m.height
	if height < 1 {
		height = 24
	}
	muted := th.fg(th.muted)
	if !m.loaded {
		return newAltView(strings.Join([]string{
			th.headerBar(fullWidth, th.badge("LOADING", th.muted), ""),
			"",
			"  Resolving your current commit and loading checks…",
			"",
			th.keys([][2]string{{"q", "quit"}}),
		}, "\n"))
	}
	if m.err != "" && m.data.out.Target.Repo == "" {
		return newAltView(strings.Join([]string{
			th.headerBar(fullWidth, th.badge("ERROR", th.fail), ""),
			"",
			ansi.Truncate("  "+th.fg(th.fail).Bold(true).Render("Unable to load CI"), fullWidth, "…"),
			ansi.Truncate("  "+safe(m.err), fullWidth, "…"),
			ansi.Truncate(muted.Render("  Check `gh auth status`, repository access and network. Retrying in 30s."), fullWidth, "…"),
			"",
			th.keys([][2]string{{"q", "quit"}}),
		}, "\n"))
	}
	out := m.data.out
	t := out.Target
	runs := m.runs()
	side := fullWidth >= 110
	width := fullWidth
	if side {
		width = fullWidth - runsPanelWidth - 1
	}
	label, vc := verdictLabel[out.Verdict], th.verdictColor(out.Verdict)
	if m.waiting && out.Verdict == model.VerdictNoRun {
		label, vc = "CHECKING CI", th.warn
	}
	meta := safe(t.Owner) + "/" + safe(t.Repo)
	if t.PRNumber > 0 {
		meta = fmt.Sprintf("PR #%d · ", t.PRNumber) + meta
	}
	if t.Branch != "" {
		meta += "  ⎇ " + safe(t.Branch)
	}
	meta += "  " + shortSHA(safe(t.SHA))
	header := th.headerBar(fullWidth, th.badge(m.modeLabel(label), vc), meta)

	var lines []string
	focusLine := -1
	add := func(s string) { lines = append(lines, ansi.Truncate(s, width, "…")) }
	note := func(s string) { add("  " + th.fg(th.warn).Bold(true).Render("!") + " " + s) }
	info := func(s string) { add("  " + th.fg(th.info).Render("›") + " " + muted.Render(s)) }
	add("")
	if m.flash != "" {
		add("  " + th.fg(th.info).Bold(true).Render("› "+m.flash))
	}
	if m.err != "" {
		add("  " + th.fg(th.fail).Render("✗ Refresh failed; showing last successful snapshot: "+safe(m.err)))
	}
	if t.Local.Dirty {
		note("Uncommitted changes are not included in CI.")
	}
	if t.Local.Unpushed && len(out.Runs) == 0 {
		note("HEAD may not be pushed.")
	}
	if len(runs) > 0 && m.selected < len(runs) {
		r := runs[m.selected]
		rc := th.stateColor(r.Status, r.Conclusion)
		pos := ""
		if len(runs) > 1 {
			pos = fmt.Sprintf(" · run %d of %d (←→)", m.selected+1, len(runs))
		}
		attempt := ""
		if r.Attempt > 1 {
			attempt = fmt.Sprintf(" · attempt %d", r.Attempt)
		}
		add("  " + th.fg(rc).Bold(true).Render(stateGlyph(r.Status, r.Conclusion)) + " " + lipgloss.NewStyle().Bold(true).Render(fmt.Sprintf("%s #%d %s", safe(r.Workflow), r.Number, runVerb(r))) +
			muted.Render(attempt+pos))
		var ev *model.Evidence
		var evErr string
		for _, re := range out.Evidence {
			if re.RunID == r.ID {
				ev = &re.Evidence
				evErr = re.Error
				break
			}
		}
		cardW := width - 2
		inner := max(4, cardW-4)
		failedJobs := 0
		for _, j := range m.allJobs() {
			if failedJob(j) {
				failedJobs++
			}
		}
		if ev == nil && evErr == "" {
			if s := situation(r, failedJobs); s != "" {
				add("  " + s)
			}
		}
		add("")
		switch {
		case evErr != "":
			note("Evidence unavailable: " + safe(evErr))
		case ev != nil && ev.Primary != nil:
			border := th.fail
			if r.Status != "completed" {
				border = th.warn
			}
			where := lipgloss.NewStyle().Bold(true).Render(safe(ev.Primary.Job) + " › " + safe(ev.Primary.StepName))
			if inner >= 48 {
				where = th.fg(th.accent).Bold(true).Render("Look here first: ") + where
			}
			body := []string{spread(ansi.Truncate(where, max(4, inner-lipgloss.Width(th.meter(string(ev.Strength)))-1), "…"), th.meter(string(ev.Strength)), inner)}
			textLines := strings.Split(ansi.Wrap(safe(ev.Primary.Text), inner, ""), "\n")
			limit := m.evidenceLineBudget()
			shown := textLines
			if len(textLines) > limit {
				shown = textLines[:limit]
			}
			for _, l := range shown {
				body = append(body, lipgloss.NewStyle().Bold(true).Foreground(th.text).Render(l))
			}
			if hidden := len(textLines) - len(shown); hidden > 0 {
				body = append(body, th.fg(th.info).Render(fmt.Sprintf("… %d more line(s) · enter shows the full log", hidden)))
			}
			why := fmt.Sprintf("line %d of the %s log · %s", ev.Primary.Line, safe(ev.Primary.Source), safe(ev.Reason))
			if ev.Coverage != "" && ev.Coverage != "full" {
				why += " · " + safe(ev.Coverage) + " log coverage"
			}
			wrapped := strings.Split(ansi.Wrap(why, inner, ""), "\n")
			if m.compactScreen() && len(wrapped) > 1 {
				wrapped = []string{ansi.Truncate(strings.Join(wrapped, " "), inner, "…")}
			} else if len(wrapped) > 2 {
				wrapped = append(wrapped[:1], ansi.Truncate(strings.Join(wrapped[1:], " "), inner, "…"))
			}
			for _, l := range wrapped {
				body = append(body, muted.Render(l))
			}
			if chip := m.attrChip(r, ev, inner); chip != "" {
				body = append(body, chip)
			}
			for _, g := range ev.Groups {
				if len(g.Jobs) > 1 {
					body = append(body, th.fg(th.info).Render("≡ Same signature in: "+safe(strings.Join(g.Jobs, ", "))+" (l: each job's raw log)"))
				}
			}
			for _, l := range th.box(cardW, border, body) {
				add("  " + l)
			}
			for _, lim := range ev.Limits {
				if lim == evidence.NotComparedLimit && m.attrResolved(r.ID) {
					continue // the attribution chip answers this now
				}
				note(safe(lim))
			}
		case ev != nil:
			body := []string{lipgloss.NewStyle().Bold(true).Render("Relay could not pick a line to look at")}
			for _, l := range strings.Split(ansi.Wrap(safe(ev.Reason), inner, ""), "\n") {
				body = append(body, muted.Render(l))
			}
			for _, l := range th.box(cardW, th.faint, body) {
				add("  " + l)
			}
			for _, lim := range ev.Limits {
				note(safe(lim))
			}
		}
		m.nextSteps(r, ev, add)
		for _, c := range out.OtherChecks {
			add("  " + th.fg(th.stateColor("completed", c.State)).Render("◇") + " " + safe(c.Name) + muted.Render(" · "+safe(c.State)+" · required unknown · "+safe(c.URL)))
		}
		if d, ok := m.data.details[r.ID]; ok {
			if r.Status != "completed" {
				for _, lg := range d.Logs {
					if len(lg.Lines) == 0 {
						continue
					}
					for _, j := range d.Jobs {
						for _, st := range j.Steps {
							if j.ID == lg.JobID && st.Number == lg.Step && st.Conclusion == "success" {
								info("Completed step log (context, not failure evidence): " + safe(j.Name) + " › " + safe(st.Name))
								add("    " + muted.Render(safe(lg.Lines[len(lg.Lines)-1])))
							}
						}
					}
				}
			}
			if len(lines) > 0 && lines[len(lines)-1] != "" {
				add("")
			}
			add("  " + th.fg(th.accent).Bold(true).Render(m.jobFilterLabel()))
			if v := m.jobView(); v != nil && (v.query != "" || m.jobSearch) {
				add("  " + muted.Render("Find job: ") + safe(v.query))
			}
			visibleJobs := m.focusJobs()
			if len(d.Jobs) > 0 && len(visibleJobs) == 0 {
				focusLine = len(lines)
				add("  " + muted.Render("No jobs match. Esc clears search; f changes filter."))
			}
			if len(d.Jobs) == 0 {
				add("  " + muted.Render("No jobs reported yet."))
			}
			nameW := 0
			for _, j := range visibleJobs {
				nameW = max(nameW, lipgloss.Width(safe(j.Name)))
			}
			nameW = min(nameW, max(10, width-24))
			for ji, j := range visibleJobs {
				jc := th.stateColor(j.Status, j.Conclusion)
				name := ansi.Truncate(safe(j.Name), nameW, "…")
				name += strings.Repeat(" ", max(0, nameW-lipgloss.Width(name)))
				bad := j.Conclusion == "failure" || j.Conclusion == "timed_out" || j.Status != "completed"
				if bad {
					name = lipgloss.NewStyle().Bold(true).Render(name)
				} else {
					name = muted.Render(name)
				}
				cursor := "  "
				if ji == m.focus {
					cursor = th.fg(th.accent).Bold(true).Render("▸ ")
					plain := ansi.Strip(name)
					trimmed := strings.TrimRight(plain, " ")
					name = lipgloss.NewStyle().Bold(true).Underline(true).Render(trimmed) + strings.Repeat(" ", len(plain)-len(trimmed))
					focusLine = len(lines)
				}
				add(cursor + th.fg(jc).Bold(true).Render(stateGlyph(j.Status, j.Conclusion)) + " " + name + "  " + th.fg(jc).Render(safe(firstNonEmpty(j.Conclusion, j.Status))))
				pending := 0
				for _, s := range j.Steps {
					if s.Status == "pending" || s.Status == "queued" || s.Status == "waiting" {
						pending++
						continue
					}
					if s.Status != "completed" || s.Conclusion == "failure" || s.Conclusion == "timed_out" {
						noteText := ""
						if s.Status != "completed" {
							noteText = " · log not available yet"
						}
						sc := th.stateColor(s.Status, s.Conclusion)
						add("    " + th.fg(th.faint).Render("└") + " " + safe(s.Name) + "  " + th.fg(sc).Render(safe(firstNonEmpty(s.Conclusion, s.Status))) + muted.Render(noteText))
					}
				}
				if pending > 0 {
					add("    " + th.fg(th.faint).Render("└") + " " + muted.Render(fmt.Sprintf("+%d pending step(s)", pending)))
				}
			}
		} else if er := m.data.errors[r.ID]; er != "" {
			note("Jobs unavailable: " + safe(er))
		} else {
			add("  " + muted.Render("Loading job detail for selected run…"))
		}
	} else if out.Verdict != model.VerdictNoRun || len(out.Notes) == 0 {
		add("  " + muted.Render("No current workflow runs."))
	}
	ctx := false
	if pr := out.MergedPRChecks; pr != nil {
		for i, line := range mergedPRLines(pr) {
			if i == 0 {
				add("  " + th.fg(th.info).Render("↳") + " " + safe(line))
			} else {
				add("    " + muted.Render(safe(line)))
			}
		}
		ctx = true
	}
	if out.History != nil {
		h := out.History
		hc := th.stateColor(h.Status, h.Conclusion)
		add("  " + th.fg(hc).Render(stateGlyph(h.Status, h.Conclusion)) + " " + muted.Render(fmt.Sprintf("Previous run (not this commit): %s #%d · %s · %s", safe(h.Workflow), h.Number, shortSHA(safe(h.HeadSHA)), safe(firstNonEmpty(h.Conclusion, h.Status)))))
		ctx = true
	}
	if ctx && len(out.Notes) > 0 {
		add("")
	}
	for _, n := range out.Notes {
		info(safe(n))
	}
	for _, lim := range out.Limits {
		note(safe(lim))
	}
	if len(runs) == 0 {
		for _, c := range out.OtherChecks {
			add("  " + th.fg(th.stateColor("completed", c.State)).Render("◇") + " " + safe(c.Name) + muted.Render(" · "+safe(c.State)+" · required unknown · "+safe(c.URL)))
		}
	}

	// Header and footer stay fixed; the body pages instead of hiding detail.
	m.maxScroll = 0
	available := max(1, height-2)
	if len(lines) > available {
		m.maxScroll = len(lines) - available
		if m.followFocus && focusLine >= 0 {
			if focusLine < m.scroll {
				m.scroll = focusLine
			} else if focusLine >= m.scroll+available {
				m.scroll = focusLine - available + 1
			}
		}
		m.scroll = min(m.scroll, m.maxScroll)
		lines = lines[m.scroll : m.scroll+available]
	} else {
		m.scroll = 0
	}
	m.followFocus = false
	if side {
		panel := m.runsPanel(runs, min(available, 3+2*max(1, len(runs))))
		for len(lines) < len(panel) {
			lines = append(lines, "")
		}
		for i := range lines {
			right := ""
			if i < len(panel) {
				right = panel[i]
			}
			lines[i] = lines[i] + strings.Repeat(" ", max(0, width-lipgloss.Width(lines[i]))) + " " + right
		}
	}
	view := append([]string{header}, lines...)
	if height > 1 {
		for len(view) < height-1 {
			view = append(view, "")
		}
		view = append(view, ansi.Truncate(m.footer(runs), fullWidth, "…"))
	}
	return newAltView(strings.Join(view, "\n"))
}

// runsPanel lists runs on the current commit inside a bordered box.
func (m *tuiModel) runsPanel(runs []model.Run, height int) []string {
	th := m.th
	inner := runsPanelWidth - 4
	body := []string{lipgloss.NewStyle().Bold(true).Render("RUNS") + th.fg(th.muted).Render(" · this commit")}
	if len(runs) == 0 {
		body = append(body, th.fg(th.muted).Render("No runs on this commit"))
	}
	for i, r := range runs {
		c := th.stateColor(r.Status, r.Conclusion)
		name := ansi.Truncate(fmt.Sprintf("%s #%d", safe(r.Workflow), r.Number), inner-4, "…")
		state := th.fg(th.muted).Render("    " + safe(firstNonEmpty(r.Conclusion, r.Status)))
		if i == m.selected {
			body = append(body, th.fg(th.accent).Bold(true).Render("› ")+th.fg(c).Bold(true).Render(stateGlyph(r.Status, r.Conclusion))+" "+lipgloss.NewStyle().Bold(true).Foreground(th.accent).Render(name), state)
		} else {
			body = append(body, "  "+th.fg(c).Render(stateGlyph(r.Status, r.Conclusion))+" "+name, state)
		}
	}
	for len(body) < height-2 {
		body = append(body, "")
	}
	return th.box(runsPanelWidth, th.faint, body)
}

// orderJobs puts failed and unfinished jobs first, keeping GitHub's order otherwise.
func orderJobs(jobs []model.Job) []model.Job {
	out := make([]model.Job, 0, len(jobs))
	for _, pass := range []bool{true, false} {
		for _, j := range jobs {
			bad := j.Conclusion == "failure" || j.Conclusion == "timed_out" || j.Status != "completed"
			if bad == pass {
				out = append(out, j)
			}
		}
	}
	return out
}

// logsAvailable reports whether l and / can show something for this run.
func (m *tuiModel) logsAvailable(r model.Run) bool {
	if set, ok := m.logs[r.ID]; ok && len(set.sections) > 0 {
		return true
	}
	d, ok := m.data.details[r.ID]
	if !ok {
		return r.Status != "completed" || (r.Conclusion != "success" && r.Conclusion != "skipped")
	}
	for _, j := range d.Jobs {
		if j.Status != "completed" || j.Conclusion == "failure" || j.Conclusion == "timed_out" {
			return true
		}
	}
	return false
}

func (m *tuiModel) footer(runs []model.Run) string {
	if m.jobSearch {
		q := ""
		if v := m.jobView(); v != nil {
			q = v.query
		}
		return m.th.fg(m.th.accent).Bold(true).Render(" jobs> ") + safe(q) + "▏  enter apply · esc cancel · ctrl+u clear"
	}
	pairs := [][2]string{{"d", "simple"}, {"q", "quit"}, {"?", "keys"}}
	if m.selected < len(runs) {
		r := runs[m.selected]
		jobs := m.focusJobs()
		if len(jobs) > 0 && jobHasFailureLog(jobs[min(m.focus, len(jobs)-1)]) || len(jobs) == 0 && len(m.allJobs()) == 0 && m.logsAvailable(r) {
			pairs = append(pairs, [2]string{"enter", "open log"})
		}
		if len(jobs) > 1 {
			pairs = append(pairs, [2]string{"↑↓", "job"})
		}
		if len(runs) > 1 {
			pairs = append(pairs, [2]string{"←→", "run"})
		}
		if m.logsAvailable(r) && m.maxScroll == 0 {
			pairs = append(pairs, [2]string{"/", "logs"})
		}
		if m.rangeAvailable(r) {
			pairs = append(pairs, [2]string{"c", "range"})
		}
		if r.ID > 0 && !m.opts.demo && m.maxScroll == 0 {
			pairs = append(pairs, [2]string{"o", "GitHub"})
		}
	}
	switch {
	case m.scroll > 0 && m.scroll < m.maxScroll:
		pairs = append(pairs, [2]string{"pgup/pgdn", "scroll"})
	case m.scroll > 0:
		pairs = append(pairs, [2]string{"pgup", "scroll"})
	case m.scroll < m.maxScroll:
		pairs = append(pairs, [2]string{"pgdn", "more"})
	}
	suffix := "   ⟳ auto-refresh"
	if m.opts.demo {
		suffix = "   DEMO · offline sample"
	}
	s := m.th.keys(pairs) + m.th.fg(m.th.faint).Render(suffix)
	if m.selected >= len(runs) {
		s += m.th.fg(m.th.faint).Render(" · no run to open")
	}
	return s
}

// compactScreen is true when the first screen cannot afford a tall evidence card.
func (m *tuiModel) compactScreen() bool { return m.height > 0 && m.height <= 30 }

// evidenceLineBudget bounds the wrapped evidence text so the job list, focus and
// filter stay on the first screen. The full line is one enter away.
func (m *tuiModel) evidenceLineBudget() int {
	switch {
	case m.height <= 0:
		return 4
	case m.height <= 26:
		return 2
	case m.height <= 34:
		return 3
	default:
		return 6
	}
}
