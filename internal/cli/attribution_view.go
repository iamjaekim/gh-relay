package cli

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/attribution"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// attrMsg delivers one run's history check. It never replaces evidence.
type attrMsg struct {
	runID   int64
	attempt int
	res     *attribution.RunResult
	err     string
}

type attrEntry struct {
	attempt int
	loading bool
	res     *attribution.RunResult
	err     string
}

type rangeViewState struct {
	runID  int64
	scroll int
}

func lookupAttribution(deps Deps) func(model.Target, model.Run, model.RunEvidence) attrMsg {
	return func(t model.Target, r model.Run, re model.RunEvidence) (msg attrMsg) {
		msg = attrMsg{runID: r.ID, attempt: r.Attempt}
		defer func() {
			if recover() != nil {
				msg.res, msg.err = nil, "history check failed"
			}
		}()
		newClient := deps.NewAttributionClient
		if newClient == nil {
			newClient = deps.NewClient
		}
		api, err := newClient(t.Host)
		if err != nil {
			msg.err = "history unavailable"
			return msg
		}
		var raw fetch.Downloader
		if deps.NewRaw != nil {
			if d, rerr := deps.NewRaw(t.Host); rerr == nil {
				raw = d
			}
		}
		res := attribution.Lookup(api, t, r, re.Jobs, re.Evidence, raw)
		msg.res = &res
		return msg
	}
}

// attributionCmds starts at most one history check per run attempt, only for
// completed failed runs whose evidence is already on screen.
func (m *tuiModel) attributionCmds() []tea.Cmd {
	if m.attribute == nil {
		return nil
	}
	var cmds []tea.Cmd
	t := m.data.out.Target
	for _, re := range m.data.out.Evidence {
		if re.Error != "" || len(re.Jobs) == 0 {
			continue
		}
		for _, r := range m.data.out.Runs {
			if r.ID != re.RunID || r.Status != "completed" {
				continue
			}
			if e, ok := m.attr[r.ID]; ok && e.attempt == r.Attempt {
				break
			}
			m.attr[r.ID] = &attrEntry{attempt: r.Attempt, loading: true}
			run, ev, look := r, re, m.attribute
			cmds = append(cmds, func() tea.Msg { return look(t, run, ev) })
			break
		}
	}
	return cmds
}

func (m *tuiModel) applyAttr(x attrMsg) {
	e := m.attr[x.runID]
	if e == nil || e.attempt != x.attempt {
		return // a newer attempt superseded this result
	}
	e.loading = false
	e.res = x.res
	e.err = x.err
}

// attrDecision picks the decision for the job behind the primary evidence,
// falling back to the conservative run-level summary.
func (m *tuiModel) attrDecision(runID int64, ev *model.Evidence) (*attribution.Decision, *attrEntry) {
	e := m.attr[runID]
	if e == nil || e.res == nil {
		return nil, e
	}
	if ev != nil && ev.Primary != nil {
		for i := range e.res.Jobs {
			if e.res.Jobs[i].Job == ev.Primary.Job {
				return &e.res.Jobs[i].Decision, e
			}
		}
	}
	return &e.res.Summary, e
}

// attrResolved reports a finished history check with a result.
func (m *tuiModel) attrResolved(runID int64) bool {
	e := m.attr[runID]
	return e != nil && !e.loading && e.err == "" && e.res != nil
}

func (m *tuiModel) selectedEvidence(r model.Run) *model.Evidence {
	for i := range m.data.out.Evidence {
		if m.data.out.Evidence[i].RunID == r.ID {
			return &m.data.out.Evidence[i].Evidence
		}
	}
	return nil
}

func (m *tuiModel) rangeAvailable(r model.Run) bool {
	d, _ := m.attrDecision(r.ID, m.selectedEvidence(r))
	return d != nil && d.Range != nil
}

// chipParts names the class in the PRD's words. Every label is a word, so the
// chip stays readable without color.
func (m *tuiModel) chipParts(r model.Run, d attribution.Decision) (string, string, color.Color) {
	th := m.th
	wf := firstNonEmpty(safe(r.Workflow), "run")
	switch d.Class {
	case attribution.Flaky:
		if f := d.Flaky; f != nil && f.Source == "attempt" {
			return "FLAKY", fmt.Sprintf("passed on attempt %d · same commit", f.Attempt), th.info
		} else if f != nil {
			return "FLAKY", fmt.Sprintf("passed in %s #%d (%s) · same commit", wf, f.RunNumber, safe(f.Event)), th.info
		}
		return "FLAKY", "passed on the same commit", th.info
	case attribution.New:
		detail := ""
		if b := d.Baseline; b != nil {
			detail = fmt.Sprintf("%s #%d on %s", wf, b.RunNumber, safe(b.Branch))
		}
		if d.Range != nil {
			detail += fmt.Sprintf(" · %d commit(s) since", d.Range.Ahead)
		}
		return "NEW SINCE VERIFIED BASE", detail, th.fail
	case attribution.AlsoOnBase:
		branch, detail := "BASE", ""
		if b := d.Baseline; b != nil {
			branch = strings.ToUpper(safe(b.Branch))
			detail = fmt.Sprintf("%s #%d", wf, b.RunNumber)
		}
		switch {
		case d.Strength == "high":
			detail += " · same error"
		case strings.Contains(strings.Join(d.Reasons, " "), "differ"):
			detail += " · different error"
		default:
			detail += " · error not compared"
		}
		return "ALSO FAILING ON " + branch, detail, th.warn
	}
	if st := d.Streak; st != nil && st.ObservedFailedRuns > 1 {
		at := ""
		if !st.BoundaryObserved {
			at = "at least "
		}
		return "UNKNOWN", fmt.Sprintf("failing since %s #%d · %s%d runs", wf, st.OldestRunNumber, at, st.ObservedFailedRuns), th.muted
	}
	if b := d.Baseline; b != nil {
		return "UNKNOWN", fmt.Sprintf("base unverified since %s #%d (%s)", wf, b.RunNumber, safe(b.Conclusion)), th.muted
	}
	return "UNKNOWN", "no comparable base run", th.muted
}

// attrChip is one line inside the evidence card. Loading and errors are quiet
// and never hide the evidence above them.
func (m *tuiModel) attrChip(r model.Run, ev *model.Evidence, width int) string {
	th := m.th
	muted := th.fg(th.muted)
	d, e := m.attrDecision(r.ID, ev)
	switch {
	case e == nil:
		return ""
	case e.loading:
		return muted.Render("◌ checking history…")
	case e.err != "" || d == nil:
		return muted.Render("◌ history unavailable · evidence is unaffected")
	}
	label, detail, c := m.chipParts(r, *d)
	left := th.badge(label, c) + " " + muted.Render(detail)
	if d.Class == attribution.Unknown {
		return ansi.Truncate(left, width, "…")
	}
	right := th.meter(d.Strength)
	return spread(ansi.Truncate(left, max(8, width-lipgloss.Width(right)-2), "…"), right, width)
}

func (m *tuiModel) updateRange(x tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch x.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "backspace", "left", "c":
		m.rv = nil
	case "j", "down":
		m.rv.scroll++
	case "k", "up":
		m.rv.scroll = max(0, m.rv.scroll-1)
	case "pgdown", "space":
		m.rv.scroll += max(1, m.height-4)
	case "pgup":
		m.rv.scroll = max(0, m.rv.scroll-max(1, m.height-4))
	}
	return m, nil
}

// rangeView lists what changed between the compared base and the inspected
// commit. It is context for a human, never a claim about who broke what.
func (m *tuiModel) rangeView() tea.View {
	th := m.th
	w, h := max(20, m.width), max(6, m.height)
	muted := th.fg(th.muted)
	var run model.Run
	for _, r := range m.data.out.Runs {
		if r.ID == m.rv.runID {
			run = r
		}
	}
	d, _ := m.attrDecision(run.ID, m.selectedEvidence(run))
	var lines []string
	add := func(s string) { lines = append(lines, ansi.Truncate(s, w, "…")) }
	wrap := func(s string, st lipgloss.Style) {
		for _, l := range strings.Split(ansi.Wrap(s, max(10, w-4), ""), "\n") {
			add("  " + st.Render(l))
		}
	}
	meta := fmt.Sprintf("%s #%d", safe(run.Workflow), run.Number)
	if d == nil || d.Range == nil {
		add("")
		add("  " + muted.Render("No compared range for this run."))
	} else {
		rg := d.Range
		meta += fmt.Sprintf("  %s → %s", shortSHA(safe(rg.BaseSHA)), shortSHA(safe(rg.HeadSHA)))
		add("")
		label, detail, c := m.chipParts(run, *d)
		add("  " + th.badge(label, c) + " " + muted.Render(detail))
		listing := "complete list"
		if !rg.Complete {
			listing = "partial list"
		}
		add("  " + muted.Render(fmt.Sprintf("%d commit(s) ahead, %d behind · %s", rg.Ahead, rg.Behind, listing)))
		wrap("Context, not cause: a commit or file listed here is not proof that it broke anything.", th.fg(th.warn))
		for _, r := range d.Reasons {
			wrap(safe(r), muted)
		}
		add("")
		inEv := map[string]bool{}
		title := "FILES IN EVIDENCE"
		if !rg.FilesInEvidenceComplete {
			title += " (may be incomplete)"
		}
		add("  " + th.rule(w-4, title))
		if len(rg.FilesInEvidence) == 0 {
			add("  " + muted.Render("No changed file is named in the selected evidence."))
		}
		for _, f := range rg.FilesInEvidence {
			inEv[f] = true
			add("  " + th.fg(th.accent).Render("◆") + " " + lipgloss.NewStyle().Bold(true).Render(safe(f)))
		}
		add("")
		add("  " + th.rule(w-4, fmt.Sprintf("COMMITS (%d)", len(rg.Commits))))
		for _, cm := range rg.Commits {
			author := ""
			if cm.Author != "" {
				author = muted.Render(" · " + safe(cm.Author))
			}
			add("  " + th.fg(th.accent).Render(shortSHA(safe(cm.SHA))) + " " + safe(cm.Subject) + author)
		}
		var others []string
		for _, f := range rg.Files {
			if !inEv[f] {
				others = append(others, f)
			}
		}
		if len(others) > 0 || !rg.FilesComplete {
			add("")
			title := fmt.Sprintf("OTHER CHANGED FILES (%d)", len(others))
			if !rg.FilesComplete {
				title += " (may be truncated)"
			}
			add("  " + th.rule(w-4, title))
			for _, f := range others {
				add("  " + muted.Render("· "+safe(f)))
			}
		}
	}
	available := h - 2
	maxScroll := max(0, len(lines)-available)
	m.rv.scroll = min(m.rv.scroll, maxScroll)
	if len(lines) > available {
		lines = lines[m.rv.scroll : m.rv.scroll+available]
	}
	view := append([]string{th.headerBar(w, th.badge(m.modeLabel("RANGE"), th.accent), meta)}, lines...)
	for len(view) < h-1 {
		view = append(view, "")
	}
	pairs := [][2]string{{"esc", "back"}}
	if maxScroll > 0 {
		pairs = append(pairs, [2]string{"↑↓", "scroll"})
	}
	pairs = append(pairs, [2]string{"?", "keys"}, [2]string{"q", "quit"})
	view = append(view, ansi.Truncate(th.keys(pairs), w, "…"))
	return newAltView(strings.Join(view, "\n"))
}
