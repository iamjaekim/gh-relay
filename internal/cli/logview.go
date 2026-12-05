package cli

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// maxPrevAttempts bounds extra API calls when comparing retried runs.
const maxPrevAttempts = 2

// logRow is one rendered row of the full log view. Consecutive identical
// lines are folded into one row with a repeat count; the raw line numbers
// stay visible so nothing is hidden without a trace.
type logRow struct {
	jobID   int64
	header  bool
	section int
	text    string
	lower   string
	first   int // 1-based line in the source log
	last    int
	repeat  int
}

type logSection struct {
	title    string
	jobID    int64
	step     int
	source   string
	complete bool
	lines    int
	startRow int
}

// attemptNote compares a previous attempt's primary evidence with the latest.
type attemptNote struct {
	attempt int
	text    string
}

type logSet struct {
	sourceLogs []model.Log
	compared   bool
	attempt    int
	status     string
	rows       []logRow
	sections   []logSection
	attempts   []attemptNote
	err        string
}

type logsMsg struct {
	runID int64
	set   *logSet
}

type logViewState struct {
	runID      int64
	offset     int
	searching  bool
	query      string
	matches    []int // row indexes
	cur        int
	positioned bool
	// jobID opens the log at this job's first section instead of the
	// primary evidence, when the user picked another job with enter.
	jobID int64
}

// buildLogSet turns fetched logs into folded, searchable rows.
func buildLogSet(d model.RunData) *logSet {
	set := &logSet{}
	names := map[int64]model.Job{}
	for _, j := range d.Jobs {
		names[j.ID] = j
	}
	for _, lg := range d.Logs {
		j := names[lg.JobID]
		title := safe(j.Name)
		if title == "" {
			title = fmt.Sprintf("job %d", lg.JobID)
		}
		if name := stepName(j, lg.Step); name != "" {
			title += " › " + safe(name)
		}
		sec := logSection{title: title, jobID: lg.JobID, step: lg.Step, source: lg.Source, complete: lg.Complete, lines: len(lg.Lines), startRow: len(set.rows)}
		coverage := "complete"
		if !lg.Complete {
			coverage = "partial"
		}
		head := fmt.Sprintf("==> %s [%s log, lines 1–%d, %s]", title, lg.Source, len(lg.Lines), coverage)
		if lg.Note != "" {
			head += " · " + safe(lg.Note)
		}
		set.rows = append(set.rows, logRow{header: true, section: len(set.sections), text: head, lower: strings.ToLower(head)})
		for i := 0; i < len(lg.Lines); i++ {
			text := safe(lg.Lines[i])
			n := i
			for n+1 < len(lg.Lines) && lg.Lines[n+1] == lg.Lines[i] {
				n++
			}
			set.rows = append(set.rows, logRow{section: len(set.sections), text: text, lower: strings.ToLower(text), first: i + 1, last: n + 1, repeat: n - i + 1})
			i = n
		}
		set.sections = append(set.sections, sec)
	}
	for _, g := range d.Gaps {
		j := names[g.JobID]
		t := fmt.Sprintf("==> %s [log unavailable: %s]", safe(label(j, g.Step)), safe(g.Reason))
		set.rows = append(set.rows, logRow{jobID: g.JobID, header: true, section: -1, text: t, lower: strings.ToLower(t)})
	}
	return set
}

func label(j model.Job, step int) string {
	if step == 0 {
		return j.Name
	}
	if n := stepName(j, step); n != "" {
		return j.Name + " › " + n
	}
	return fmt.Sprintf("%s › step %d", j.Name, step)
}

func stepName(j model.Job, step int) string {
	for _, s := range j.Steps {
		if s.Number == step {
			return s.Name
		}
	}
	return ""
}

// search returns row indexes whose text contains q, case-insensitively.
// Folded repeats count once. Header rows are not matches.
func (s *logSet) search(q string) []int {
	q = strings.ToLower(q)
	if q == "" {
		return nil
	}
	var out []int
	for i := range s.rows {
		if !s.rows[i].header && strings.Contains(s.rows[i].lower, q) {
			out = append(out, i)
		}
	}
	return out
}

// rowFor finds the row holding a 1-based line of a given log.
func (s *logSet) rowFor(jobID int64, step int, source string, line int) int {
	for si, sec := range s.sections {
		if sec.jobID != jobID || sec.step != step || sec.source != source {
			continue
		}
		end := len(s.rows)
		if si+1 < len(s.sections) {
			end = s.sections[si+1].startRow
		}
		for r := sec.startRow + 1; r < end; r++ {
			if s.rows[r].first <= line && line <= s.rows[r].last {
				return r
			}
		}
		return sec.startRow
	}
	return -1
}

// loadLogs fetches the selected run's failure logs once. Completed runs never
// change, so the set is cached for the session; running runs reuse the logs
// the refresh loop already fetched.
func (m *tuiModel) loadLogs(r model.Run) tea.Cmd {
	deps, out := m.deps, m.data.out
	session, demo := m.session, m.opts.demo
	detail, hasDetail := m.data.details[r.ID]
	var primary *model.Candidate
	for _, re := range out.Evidence {
		if re.RunID == r.ID {
			primary = re.Evidence.Primary
		}
	}
	return func() tea.Msg {
		if demo || (r.Status != "completed" && hasDetail) {
			set := buildLogSet(detail)
			set.attempt = r.Attempt
			set.status = r.Status
			return logsMsg{runID: r.ID, set: set}
		}
		t := out.Target
		api, err := deps.NewClient(t.Host)
		if err != nil {
			return logsMsg{runID: r.ID, set: &logSet{err: err.Error()}}
		}
		raw, err := deps.NewRaw(t.Host)
		if err != nil {
			return logsMsg{runID: r.ID, set: &logSet{err: err.Error()}}
		}
		f := &fetch.Fetcher{API: api, Raw: raw, Owner: t.Owner, Repo: t.Repo}
		if session != nil {
			f.Parallelism = tuiLogWorkers
			f.MaxLogs = tuiLogLimit
		}
		var d model.RunData
		if hasDetail && (len(detail.Logs) > 0 || len(detail.Gaps) > 0) {
			d = detail
		} else if session != nil {
			d, err = session.collect(t, r)
		} else {
			d, err = f.Collect(r)
		}
		if err != nil {
			return logsMsg{runID: r.ID, set: &logSet{err: err.Error()}}
		}
		set := buildLogSet(d)
		set.sourceLogs = d.Logs
		set.attempt = r.Attempt
		set.status = r.Status
		set.compared = true
		if r.Attempt > 1 && primary != nil {
			for a := r.Attempt - 1; a >= 1 && a >= r.Attempt-maxPrevAttempts; a-- {
				prev := r
				prev.Attempt = a
				pd, err := f.Collect(prev)
				note := attemptNote{attempt: a}
				switch {
				case err != nil:
					note.text = "logs unavailable"
				default:
					ev := evidence.Analyze(pd)
					switch {
					case ev.Primary == nil:
						note.text = "no comparable evidence"
					case ev.Primary.Signature == primary.Signature:
						note.text = "same failure signature"
					default:
						note.text = "different failure: " + safe(ev.Primary.Text)
					}
				}
				set.attempts = append(set.attempts, note)
			}
		}
		return logsMsg{runID: r.ID, set: set}
	}
}

func (m *tuiModel) openLogView(search bool) tea.Cmd {
	rs := m.runs()
	if m.selected >= len(rs) {
		return nil
	}
	r := rs[m.selected]
	m.lv = &logViewState{runID: r.ID, searching: search}
	if set, ok := m.logs[r.ID]; ok && r.Status == "completed" && (set.attempt == 0 || set.attempt == r.Attempt) {
		m.positionAtPrimary()
		if r.Attempt > 1 && !set.compared {
			set.compared = true
			return m.loadLogs(r)
		}
		return nil
	}
	return m.loadLogs(r)
}

func (m *tuiModel) primaryFor(runID int64) *model.Candidate {
	for _, re := range m.data.out.Evidence {
		if re.RunID == runID {
			return re.Evidence.Primary
		}
	}
	return nil
}

// positionAtPrimary opens the log at the primary evidence, not at line 1.
func (m *tuiModel) positionAtPrimary() {
	set := m.logs[m.lv.runID]
	if set == nil || m.lv.positioned {
		return
	}
	m.lv.positioned = true
	p := m.primaryFor(m.lv.runID)
	if m.lv.jobID != 0 && (p == nil || p.JobID != m.lv.jobID) {
		for _, sec := range set.sections {
			if sec.jobID == m.lv.jobID {
				m.lv.offset = sec.startRow
				return
			}
		}
		for i, row := range set.rows {
			if row.header && row.jobID == m.lv.jobID {
				m.lv.offset = i
				return
			}
		}
		// Never silently substitute another job's evidence for a missing log.
		m.lv.offset = 0
		return
	}
	if p != nil {
		if r := set.rowFor(p.JobID, p.Step, p.Source, p.Line); r >= 0 {
			m.lv.offset = max(0, r-3)
		}
	}
}

func (m *tuiModel) logPage() int { return max(1, m.height-4) }

func (m *tuiModel) updateLog(x tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	lv := m.lv
	set := m.logs[lv.runID]
	key := x.String()
	if lv.searching {
		switch key {
		case "esc":
			lv.searching = false
		case "enter", "down":
			lv.searching = false
			m.jump(1)
		case "up":
			lv.searching = false
			m.jump(-1)
		case "backspace":
			if r := []rune(lv.query); len(r) > 0 {
				lv.query = string(r[:len(r)-1])
			}
			m.refreshMatches()
		case "ctrl+c":
			return m, tea.Quit
		default:
			if x.Text != "" {
				lv.query += x.Text
				m.refreshMatches()
			}
		}
		return m, nil
	}
	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc", "backspace", "left":
		m.lv = nil
		return m, nil
	case "/":
		// A new search starts empty; n/N keep working on the last result until typing.
		lv.searching = true
		lv.query = ""
		lv.matches = nil
		lv.cur = -1
	case "enter", "n":
		m.jump(1)
	case "shift+enter", "N":
		m.jump(-1)
	case "j", "down":
		lv.offset++
	case "k", "up":
		lv.offset--
	case "pgdown", "space":
		lv.offset += m.logPage()
	case "pgup":
		lv.offset -= m.logPage()
	case "g", "home":
		lv.offset = 0
	case "G", "end":
		if set != nil {
			lv.offset = len(set.rows)
		}
	case "tab":
		m.nextSection(1)
	case "shift+tab":
		m.nextSection(-1)
	case "e":
		m.lv.positioned = false
		m.positionAtPrimary()
	}
	m.clampLog()
	return m, nil
}

func (m *tuiModel) refreshMatches() {
	if set := m.logs[m.lv.runID]; set != nil {
		m.lv.matches = set.search(m.lv.query)
		m.lv.cur = -1
	}
}

// jump moves to the next (dir=1) or previous (dir=-1) match after the view top.
func (m *tuiModel) jump(dir int) {
	lv := m.lv
	if len(lv.matches) == 0 {
		return
	}
	if lv.cur < 0 {
		lv.cur = 0
		for i, r := range lv.matches {
			if r >= lv.offset {
				lv.cur = i
				break
			}
		}
		if dir < 0 {
			lv.cur = (lv.cur - 1 + len(lv.matches)) % len(lv.matches)
		}
	} else {
		lv.cur = (lv.cur + dir + len(lv.matches)) % len(lv.matches)
	}
	lv.offset = max(0, lv.matches[lv.cur]-3)
	m.clampLog()
}

func (m *tuiModel) nextSection(dir int) {
	set := m.logs[m.lv.runID]
	if set == nil || len(set.sections) == 0 {
		return
	}
	cur := 0
	for i, s := range set.sections {
		if s.startRow <= m.lv.offset {
			cur = i
		}
	}
	cur = (cur + dir + len(set.sections)) % len(set.sections)
	m.lv.offset = set.sections[cur].startRow
}

func (m *tuiModel) clampLog() {
	set := m.logs[m.lv.runID]
	n := 0
	if set != nil {
		n = len(set.rows)
	}
	m.lv.offset = min(max(0, m.lv.offset), max(0, n-m.logPage()))
}

// logView renders only the visible rows so very large logs stay responsive.
func (m *tuiModel) logView() tea.View {
	th := m.th
	width, height := m.width, max(3, m.height)
	if width < 1 {
		width = 80
	}
	lv := m.lv
	muted := th.fg(th.muted)
	var lines []string
	add := func(s string) { lines = append(lines, ansi.Truncate(s, width, "…")) }
	run := ""
	for _, r := range m.data.out.Runs {
		if r.ID == lv.runID {
			run = fmt.Sprintf("%s #%d · attempt %d", safe(r.Workflow), r.Number, r.Attempt)
		}
	}
	add(th.headerBar(width, th.badge(m.modeLabel("LOGS"), th.info), run))
	set := m.logs[lv.runID]
	status := ""
	switch {
	case set == nil:
		add("")
		add("  " + muted.Render("Loading failed-step logs…"))
	case set.err != "":
		add("")
		add("  " + th.fg(th.fail).Render("✗ Logs unavailable: "+safe(set.err)))
	case len(set.sections) == 0:
		add("")
		add("  " + muted.Render("Nothing to search: this run has no failed-step logs."))
		for _, r := range set.rows {
			add("  " + muted.Render(r.text))
		}
	default:
		total := 0
		partial := []string{}
		for _, s := range set.sections {
			total += s.lines
			if !s.complete {
				partial = append(partial, s.title)
			}
		}
		scope := fmt.Sprintf("%d log(s), %d lines", len(set.sections), total)
		if len(partial) > 0 {
			scope += "; partial: " + strings.Join(partial, ", ")
		}
		for _, a := range set.attempts {
			add("  " + th.fg(th.info).Render("↺") + " " + muted.Render(fmt.Sprintf("attempt %d: %s", a.attempt, a.text)))
		}
		if ev := m.evidenceFor(lv.runID); ev != nil {
			for _, g := range ev.Groups {
				if len(g.Jobs) > 1 {
					add("  " + th.fg(th.info).Render("≡") + " " + muted.Render(fmt.Sprintf("same signature in %d jobs: %s (tab jumps between job logs)", len(g.Jobs), safe(strings.Join(g.Jobs, ", ")))))
				}
			}
		}
		switch {
		case lv.query == "":
			status = "searching " + scope
		case len(lv.matches) == 0:
			status = fmt.Sprintf("no matches for %q in %s", lv.query, scope)
		default:
			cur := lv.cur + 1
			if lv.cur < 0 {
				cur = 0
			}
			status = fmt.Sprintf("%d/%d matches for %q in %s (repeats folded)", cur, len(lv.matches), lv.query, scope)
		}
		primaryRow := -1
		if p := m.primaryFor(lv.runID); p != nil {
			primaryRow = set.rowFor(p.JobID, p.Step, p.Source, p.Line)
		}
		current := -1
		if lv.cur >= 0 && lv.cur < len(lv.matches) {
			current = lv.matches[lv.cur]
		}
		gutter := th.fg(th.faint).Render(" │ ")
		room := height - len(lines) - 2
		for i := lv.offset; i < len(set.rows) && room > 0; i++ {
			r := set.rows[i]
			if r.header {
				title := strings.TrimPrefix(r.text, "==> ")
				add(th.fg(th.faint).Render("── ") + th.fg(th.accent).Bold(true).Render(title) + " " + th.fg(th.faint).Render(strings.Repeat("─", max(0, width-lipgloss.Width(title)-4))))
				room--
				continue
			}
			num := muted.Render(fmt.Sprintf("%6d", r.first))
			mark := "  "
			text := th.highlight(r.text, r.lower, lv.query)
			switch {
			case i == current:
				mark = th.fg(th.warn).Bold(true).Render("› ")
				num = th.fg(th.warn).Bold(true).Render(fmt.Sprintf("%6d", r.first))
			case i == primaryRow:
				mark = th.fg(th.fail).Bold(true).Render("▶ ")
				num = th.fg(th.fail).Bold(true).Render(fmt.Sprintf("%6d", r.first))
			}
			if i == primaryRow && lv.query == "" {
				text = lipgloss.NewStyle().Bold(true).Background(th.primaryBg).Render(r.text)
			}
			if r.repeat > 1 {
				text += "  " + lipgloss.NewStyle().Foreground(th.onFill).Background(th.faint).Render(fmt.Sprintf(" ×%d ", r.repeat)) + muted.Render(fmt.Sprintf(" lines %d–%d folded", r.first, r.last))
			}
			add(mark + num + gutter + text)
			room--
		}
	}
	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	if len(lines) > height-2 {
		lines = lines[:height-2]
	}
	add(muted.Render("  " + status))
	prev := [2]string{"N", "prev"}
	if m.keyDisambiguation {
		prev = [2]string{"shift+enter/N", "prev"}
	}
	pairs := [][2]string{{"esc", "back"}, {"↑↓", "scroll"}, {"/", "search"}}
	if len(lv.matches) > 0 {
		pairs = append(pairs, [2]string{"enter/n", "next"}, prev)
	}
	pairs = append(pairs, [2]string{"tab", "next job"}, [2]string{"e", "evidence"}, [2]string{"?", "keys"}, [2]string{"q", "quit"})
	footer := th.keys(pairs)
	if lv.searching {
		footer = " " + th.fg(th.accent).Bold(true).Render("/") + safe(lv.query) + th.fg(th.accent).Render("▌") + muted.Render("   enter/↓ next · ↑ previous · esc stop typing")
	}
	add(footer)
	return newAltView(strings.Join(lines, "\n"))
}

func (m *tuiModel) evidenceFor(runID int64) *model.Evidence {
	for i := range m.data.out.Evidence {
		if m.data.out.Evidence[i].RunID == runID {
			return &m.data.out.Evidence[i].Evidence
		}
	}
	return nil
}
