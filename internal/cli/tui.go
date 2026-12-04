package cli

import (
	"fmt"
	"io"
	"os"
	osexec "os/exec"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

type tuiData struct {
	out     Output
	details map[int64]model.RunData
	errors  map[int64]string
}
type snapshotMsg struct {
	data tuiData
	err  error
}
type tickMsg struct{ generation uint64 }
type browserMsg struct{ err error }
type tuiModel struct {
	waiting           bool
	scroll            int
	maxScroll         int
	generation        uint64
	graceChecks       int
	opts              options
	deps              Deps
	width, height     int
	data              tuiData
	err               string
	loaded, loading   bool
	selected          int
	load              func(int64) snapshotMsg
	open              func(model.Target, model.Run) tea.Cmd
	logs              map[int64]*logSet
	lv                *logViewState
	th                theme
	keyDisambiguation bool
	// Attribution loads after the first screen and never blocks evidence.
	attr      map[int64]*attrEntry
	attribute func(model.Target, model.Run, model.RunEvidence) attrMsg
	rv        *rangeViewState
}

func isTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) && term.IsTerminal(int(os.Stdin.Fd()))
}
func startTUI(opts options, stdout io.Writer, deps Deps) error {
	if opts.demo {
		_, err := tea.NewProgram(newTUIModel(opts, deps), tea.WithOutput(stdout), tea.WithInput(os.Stdin)).Run()
		if err != nil {
			return &exitError{ExitError, err}
		}
		return nil
	}
	repo, _, _, err := resolveRepo(opts.repo, deps)
	if err != nil {
		return &exitError{ExitUsage, err}
	}
	cached, err := ghapi.NewCached(repo.Host)
	if err != nil {
		return &exitError{ExitError, err}
	}
	deps.NewClient = func(string) (ghapi.Getter, error) { return cached, nil }
	m := newTUIModel(opts, deps)
	_, err = tea.NewProgram(m, tea.WithOutput(stdout), tea.WithInput(os.Stdin)).Run()
	if err != nil {
		return &exitError{ExitError, err}
	}
	return nil
}
func newTUIModel(opts options, deps Deps) *tuiModel {
	m := &tuiModel{opts: opts, deps: deps, width: 80, height: 24, loading: true}
	m.load = func(id int64) snapshotMsg { return loadTUI(opts, deps, id) }
	m.open = openRun
	m.logs = map[int64]*logSet{}
	m.attr = map[int64]*attrEntry{}
	m.attribute = lookupAttribution(deps)
	m.th = newTheme(true)
	if opts.demo {
		m.attribute = nil
		m.open = nil
		m.data = demoSnapshot().data
		m.loaded, m.loading = true, false
		for id, data := range m.data.details {
			m.logs[id] = buildLogSet(data)
		}
		for i := range m.data.out.Attribution {
			r := &m.data.out.Attribution[i]
			m.attr[r.RunID] = &attrEntry{attempt: 1, res: r}
		}
	}
	return m
}
func loadTUI(opts options, deps Deps, selectedID int64) snapshotMsg {
	if opts.demo {
		return demoSnapshot()
	}
	out, err := collectOutput(opts, deps)
	if err != nil {
		return snapshotMsg{err: err}
	}
	d := tuiData{out: out, details: map[int64]model.RunData{}, errors: map[int64]string{}}
	if len(out.Runs) == 0 {
		return snapshotMsg{data: d}
	}
	t := out.Target
	api, err := deps.NewClient(t.Host)
	if err != nil {
		return snapshotMsg{data: d, err: err}
	}
	raw, err := deps.NewRaw(t.Host)
	if err != nil {
		return snapshotMsg{data: d, err: err}
	}
	f := &fetch.Fetcher{API: api, Raw: raw, Owner: t.Owner, Repo: t.Repo}
	// Bound load, show an explicit cap. Prioritize failed then running runs.
	runs := orderRuns(out.Runs)
	if selectedID != 0 {
		for i, r := range runs {
			if r.ID == selectedID && i > 0 {
				runs = append([]model.Run{r}, append(runs[:i], runs[i+1:]...)...)
				break
			}
		}
	}
	if len(runs) > 3 {
		d.out.Limits = append(d.out.Limits, "Job detail loaded for up to 3 runs; select another to load it.")
		runs = runs[:3]
	}
	for _, r := range runs {
		jobs, e := f.Jobs(r.ID, r.Attempt)
		if e != nil {
			d.errors[r.ID] = e.Error()
			continue
		}
		data := model.RunData{Run: r, Jobs: jobs, Logs: []model.Log{}, Gaps: []model.LogGap{}}
		// The shared engine analyzes only its first three failures. Fetch the
		// selected failure on demand even if it falls outside that cap.
		hasEvidence := false
		for _, ev := range d.out.Evidence {
			if ev.RunID == r.ID {
				hasEvidence = true
				break
			}
		}
		if r.ID == selectedID && !hasEvidence && r.Status == "completed" && (r.Conclusion == "failure" || r.Conclusion == "timed_out" || r.Conclusion == "startup_failure") {
			failed, e := f.Collect(r)
			if e != nil {
				d.out.Evidence = append(d.out.Evidence, model.RunEvidence{RunID: r.ID, Workflow: r.Workflow, URL: r.URL, Error: e.Error(), Evidence: evidence.Analyze(model.RunData{})})
			} else {
				d.out.Evidence = append(d.out.Evidence, model.RunEvidence{RunID: r.ID, Workflow: r.Workflow, URL: r.URL, Jobs: failed.Jobs, Evidence: evidence.Analyze(failed)})
			}
		}
		// In a running job, a completed failed step may already have an accessible
		// step log even though the whole job log is still unavailable.
		if r.Status != "completed" {
			for _, j := range jobs {
				for _, s := range j.FailedSteps() {
					lg, gap := f.StepLog(j, s)
					if gap != nil {
						data.Gaps = append(data.Gaps, *gap)
					} else {
						data.Logs = append(data.Logs, *lg)
					}
				}
			}
			if len(data.Logs) > 0 || len(data.Gaps) > 0 {
				ev := evidence.Analyze(data)
				d.out.Evidence = append(d.out.Evidence, model.RunEvidence{RunID: r.ID, Workflow: r.Workflow, URL: r.URL, Evidence: ev})
			}
			for index, j := range jobs {
				if index >= 3 {
					break
				}
				if j.Status == "completed" {
					continue
				}
				for i := len(j.Steps) - 1; i >= 0; i-- {
					s := j.Steps[i]
					if s.Status == "completed" && s.Conclusion == "success" {
						lg, _ := f.StepLog(j, s)
						if lg != nil {
							data.Logs = append(data.Logs, *lg)
						}
						break
					}
				}
			}
		}
		d.details[r.ID] = data
	}
	return snapshotMsg{data: d}
}
func (m *tuiModel) Init() tea.Cmd {
	if m.opts.demo {
		return tea.RequestBackgroundColor
	}
	return tea.Batch(func() tea.Msg { return m.load(0) }, tea.RequestBackgroundColor)
}
func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch x := msg.(type) {
	case tea.BackgroundColorMsg:
		m.th = newTheme(x.IsDark())
	case tea.WindowSizeMsg:
		m.width = x.Width
		m.height = x.Height
	case tea.KeyboardEnhancementsMsg:
		m.keyDisambiguation = x.SupportsKeyDisambiguation()
	case logsMsg:
		m.logs[x.runID] = x.set
		if m.lv != nil && m.lv.runID == x.runID {
			m.positionAtPrimary()
			if m.lv.query != "" {
				m.refreshMatches()
			}
		}
	case attrMsg:
		m.applyAttr(x)
	case tea.KeyPressMsg:
		if m.rv != nil {
			return m.updateRange(x)
		}
		if m.lv != nil {
			return m.updateLog(x)
		}
		switch x.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "j", "down":
			if m.selected+1 >= len(m.data.out.Runs) {
				break
			}
			m.selected++
			m.scroll = 0
			if cmd := m.loadSelectionIfNeeded(); cmd != nil {
				return m, cmd
			}
		case "k", "up":
			if m.selected == 0 {
				break
			}
			m.selected--
			m.scroll = 0
			if cmd := m.loadSelectionIfNeeded(); cmd != nil {
				return m, cmd
			}
		case "pgdown":
			m.scroll = min(m.maxScroll, m.scroll+max(1, m.height-5))
		case "pgup":
			m.scroll = max(0, m.scroll-max(1, m.height-5))
		case "l":
			return m, m.openLogView(false)
		case "/":
			return m, m.openLogView(true)
		case "c":
			r := m.runs()
			if m.selected < len(r) && m.rangeAvailable(r[m.selected]) {
				m.rv = &rangeViewState{runID: r[m.selected].ID}
			}
		case "o":
			r := m.runs()
			if !m.opts.demo && m.selected < len(r) && r[m.selected].ID > 0 {
				return m, m.open(m.data.out.Target, r[m.selected])
			}
		}
	case snapshotMsg:
		m.loading = false
		m.loaded = true
		if x.err != nil {
			m.err = x.err.Error()
		} else {
			old := int64(0)
			rs := m.runs()
			if m.selected < len(rs) {
				old = rs[m.selected].ID
			}
			m.data = x.data
			m.err = ""
			m.selected = 0
			for i, r := range m.runs() {
				if r.ID == old {
					m.selected = i
					break
				}
			}
		}
		if m.opts.demo {
			return m, nil
		}
		var attrCmds []tea.Cmd
		if x.err == nil {
			attrCmds = m.attributionCmds()
			if cmd := m.loadSelectionIfNeeded(); cmd != nil {
				return m, tea.Batch(append(attrCmds, cmd)...)
			}
		}
		delay := 15 * time.Second
		m.waiting = false
		if x.err != nil {
			delay = 30 * time.Second
		} else if x.data.out.NoRunGrace && m.graceChecks < 3 {
			m.graceChecks++
			m.waiting = true
			delay = 3 * time.Second
		} else if x.data.out.Verdict != model.VerdictNoRun {
			m.graceChecks = 0
		}
		m.generation++
		gen := m.generation
		return m, tea.Batch(append(attrCmds, tea.Tick(delay, func(time.Time) tea.Msg { return tickMsg{generation: gen} }))...)
	case tickMsg:
		if m.opts.demo {
			return m, nil
		}
		if x.generation != m.generation {
			return m, nil
		}
		if !m.loading {
			m.loading = true
			id := int64(0)
			rs := m.runs()
			if m.selected < len(rs) {
				id = rs[m.selected].ID
			}
			return m, func() tea.Msg { return m.load(id) }
		}
	case browserMsg:
		if x.err != nil {
			m.err = "Could not open browser: " + x.err.Error()
		}
	}
	return m, nil
}
func (m *tuiModel) loadSelectionIfNeeded() tea.Cmd {
	if m.loading {
		return nil
	}
	rs := m.runs()
	if m.selected >= len(rs) {
		return nil
	}
	id := rs[m.selected].ID
	if _, ok := m.data.details[id]; ok {
		return nil
	}
	if _, ok := m.data.errors[id]; ok {
		return nil
	}
	m.loading = true
	m.generation++
	return func() tea.Msg { return m.load(id) }
}

func (m *tuiModel) runs() []model.Run { return orderRuns(m.data.out.Runs) }
func openRun(t model.Target, r model.Run) tea.Cmd {
	return func() tea.Msg {
		if r.ID <= 0 {
			return browserMsg{fmt.Errorf("no selected run")}
		}
		repo := t.Host + "/" + t.Owner + "/" + t.Repo
		cmd := osexec.Command("gh", "run", "view", fmt.Sprint(r.ID), "--repo", repo, "--web")
		err := cmd.Start()
		if err == nil {
			go cmd.Wait()
		}
		return browserMsg{err}
	}
}
func safe(s string) string {
	s = ansi.Strip(s)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u202e' || r == '\u202d' || r == '\u2066' || r == '\u2067' || r == '\u2068' || r == '\u2069' {
			return ' '
		}
		return r
	}, s)
}

var titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))
var redStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("203"))
var mutedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))

// runActionHint returns a text-only next step for the selected run. Relay never
// performs reruns or approvals.
func runActionHint(r model.Run, d model.RunData) string {
	if r.Status != "completed" {
		return ""
	}
	if r.Conclusion == "action_required" {
		return "Needs approval on GitHub before jobs can run."
	}
	if r.Conclusion != "failure" && r.Conclusion != "timed_out" {
		return ""
	}
	for _, j := range d.Jobs {
		if j.Status == "completed" && (j.Conclusion == "failure" || j.Conclusion == "timed_out") {
			return fmt.Sprintf("Rerun manually: gh run rerun %d --failed", r.ID)
		}
	}
	return ""
}

func newAltView(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	// Bubble Tea's interactive renderer requests key disambiguation (Kitty flag 1
	// plus modifyOtherKeys) for this view, so shift+enter differs where supported.
	return v
}
