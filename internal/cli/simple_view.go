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

// simpleView prioritizes the run's suggested evidence. Job selection remains
// separate and Enter always names the job it opens, including after filtering.
func (m *tuiModel) simpleView() tea.View {
	w, h := m.width, m.height
	if w < 1 {
		w = 80
	}
	if h < 1 {
		h = 24
	}
	th := m.th
	out := m.data.out
	t := out.Target
	runs := m.runs()
	label, color := verdictLabel[out.Verdict], th.verdictColor(out.Verdict)
	if m.waiting && out.Verdict == model.VerdictNoRun {
		label, color = "CHECKING CI", th.warn
	}
	meta := safe(t.Owner) + "/" + safe(t.Repo)
	if t.PRNumber > 0 {
		meta = fmt.Sprintf("PR #%d · ", t.PRNumber) + meta
	}
	if t.Branch != "" {
		meta += "  ⎇ " + safe(t.Branch)
	}
	meta += "  " + shortSHA(safe(t.SHA))
	head := th.headerBar(w, th.badge(m.modeLabel(label), color), meta)
	lines := []string{}
	add := func(s string) { lines = append(lines, ansi.Truncate(s, w, "…")) }
	warn := func(s string) { add("  " + th.fg(th.warn).Bold(true).Render("! ") + safe(s)) }
	add("")
	if m.flash != "" {
		add("  " + safe(m.flash))
	}
	if m.err != "" {
		warn("Refresh failed; showing last successful snapshot: " + m.err)
	}
	if t.Local.Dirty {
		warn("Uncommitted changes are not included in CI.")
	}
	if t.Local.Unpushed && len(out.Runs) == 0 {
		warn("HEAD may not be pushed.")
	}
	if len(out.OtherChecks) > 0 && len(runs) > 0 {
		warn("Other checks are present; d for details.")
	}
	if len(out.Limits) > 0 {
		warn(fmt.Sprintf("Some results are incomplete (%d limit(s)); d for details.", len(out.Limits)))
	}
	if len(runs) > 0 && m.selected < len(runs) {
		r := runs[m.selected]
		add("  " + th.fg(th.stateColor(r.Status, r.Conclusion)).Bold(true).Render(stateGlyph(r.Status, r.Conclusion)) + " " + lipgloss.NewStyle().Bold(true).Render(fmt.Sprintf("%s #%d %s", safe(r.Workflow), r.Number, runVerb(r))))
		if len(runs) > 1 {
			add("  " + th.fg(th.muted).Render(fmt.Sprintf("run %d/%d · ←→ switch", m.selected+1, len(runs))))
		}
		var ev *model.Evidence
		evErr := ""
		for i := range out.Evidence {
			if out.Evidence[i].RunID == r.ID {
				ev = &out.Evidence[i].Evidence
				evErr = out.Evidence[i].Error
				break
			}
		}
		// Never hide partial coverage, timeout, failed fetches or incomplete logs.
		if evErr != "" {
			warn("Evidence unavailable: " + evErr)
		}
		if ev != nil {
			gaps := 0
			for _, lim := range ev.Limits {
				if lim != evidence.NotComparedLimit {
					gaps++
				}
			}
			if ev.Coverage != "" && ev.Coverage != "full" {
				warn("Some failure logs are unavailable or incomplete; d for details.")
			} else if gaps > 0 {
				warn("Evidence has limitations; d for details.")
			}
		}
		add("")
		switch {
		case ev != nil && ev.Primary != nil:
			p := ev.Primary
			where := safe(p.Job) + " › " + safe(p.StepName)
			label := "SUGGESTED FAILURE"
			if lipgloss.Width(where)+len(label)+4 <= w {
				add("  " + th.fg(th.accent).Bold(true).Render(label) + "  " + where)
			} else {
				add("  " + th.fg(th.accent).Bold(true).Render(label))
				locations := strings.Split(ansi.Wrap(where, max(4, w-4), ""), "\n")
				for _, loc := range locations[:min(2, len(locations))] {
					add("  " + loc)
				}
			}
			wrapped := strings.Split(ansi.Wrap(safe(p.Text), max(4, w-4), ""), "\n")
			maxLines := 2
			if h >= 30 {
				maxLines = 3
			}
			for _, line := range wrapped[:min(maxLines, len(wrapped))] {
				add("  " + lipgloss.NewStyle().Bold(true).Foreground(th.text).Render(line))
			}
			if len(wrapped) > maxLines {
				add("  " + th.fg(th.muted).Render("… more in the log"))
			}
		case ev != nil:
			add("  " + safe(firstNonEmpty(ev.Reason, "No failure evidence available.")))
		case evErr == "":
			failed := 0
			for _, j := range m.allJobs() {
				if failedJob(j) {
					failed++
				}
			}
			if msg := situation(r, failed); msg != "" {
				add("  " + msg)
			} else {
				add("  " + th.fg(th.muted).Render("Loading failure evidence…"))
			}
		}
		jobs := m.focusJobs()
		if d, ok := m.data.details[r.ID]; ok {
			add("")
			add("  " + th.fg(th.accent).Bold(true).Render(m.jobFilterLabel()))
			if v := m.jobView(); v != nil && (v.query != "" || m.jobSearch) {
				add("  Find job: " + safe(v.query))
			}
			if len(jobs) == 0 && len(d.Jobs) > 0 {
				add("  No jobs match. Esc clears search; f changes filter.")
			}
			if len(jobs) == 0 && len(d.Jobs) == 0 {
				add("  No jobs reported yet.")
			}
			// Keep the focus visible without a large list pushing important context away.
			start := max(0, min(m.focus-1, len(jobs)-3))
			end := min(len(jobs), start+3)
			for i := start; i < end; i++ {
				j := jobs[i]
				cursor := "  "
				if i == m.focus {
					cursor = "▸ "
				}
				add(cursor + th.fg(th.stateColor(j.Status, j.Conclusion)).Bold(true).Render(stateGlyph(j.Status, j.Conclusion)) + " " + safe(j.Name) + th.fg(th.muted).Render("  "+safe(firstNonEmpty(j.Conclusion, j.Status))))
			}
			if len(jobs) > 3 {
				add("  " + th.fg(th.muted).Render(fmt.Sprintf("%d more job(s) · ↑↓ navigate", len(jobs)-3)))
			}
		} else if er := m.data.errors[r.ID]; er != "" {
			warn("Jobs unavailable: " + er)
		} else {
			add("  Loading jobs…")
		}
		if len(jobs) > 0 {
			j := jobs[min(m.focus, len(jobs)-1)]
			if jobHasFailureLog(j) {
				add("")
				add("  " + th.fg(th.accent).Bold(true).Render("enter") + "  open " + safe(j.Name) + " log")
			}
		} else if len(m.allJobs()) == 0 && m.logsAvailable(r) {
			add("")
			add("  " + th.fg(th.accent).Bold(true).Render("enter") + "  open failed logs")
		}
		if r.Conclusion == "action_required" && !m.opts.demo {
			add("  o  open GitHub to approve this run")
		}
	} else {
		add("  No current workflow runs.")
		for _, n := range out.Notes {
			add("  " + safe(n))
		}
		if len(out.OtherChecks) > 0 {
			warn("Other checks reported; d for details.")
		}
	}
	// Keep footer fixed and long bodies scrollable. Keep warnings at top initially.
	available := max(1, h-2)
	m.maxScroll = max(0, len(lines)-available)
	m.scroll = min(m.scroll, m.maxScroll)
	if m.followFocus {
		m.scroll = 0
	}
	m.followFocus = false
	if len(lines) > available {
		lines = lines[m.scroll:min(len(lines), m.scroll+available)]
	}
	view := append([]string{head}, lines...)
	for len(view) < h-1 {
		view = append(view, "")
	}
	pairs := [][2]string{}
	if m.selected < len(runs) {
		jobs := m.focusJobs()
		if len(jobs) > 0 && jobHasFailureLog(jobs[min(m.focus, len(jobs)-1)]) || len(jobs) == 0 && len(m.allJobs()) == 0 && m.logsAvailable(runs[m.selected]) {
			pairs = append(pairs, [2]string{"enter", "open"})
		}
		if len(jobs) > 1 {
			pairs = append(pairs, [2]string{"↑↓", "job"})
		}
	}
	pairs = append(pairs, [2]string{"d", "details"})
	if m.maxScroll > 0 {
		pairs = append(pairs, [2]string{"pgup/pgdn", "scroll"})
	}
	pairs = append(pairs, [2]string{"?", "keys"}, [2]string{"q", "quit"})
	foot := th.keys(pairs)
	if m.jobSearch {
		foot = m.footer(runs)
	}
	if m.opts.demo {
		foot += "  DEMO · offline sample"
	}
	if h > 1 {
		view = append(view, ansi.Truncate(foot, w, "…"))
	}
	return newAltView(strings.Join(view, "\n"))
}
