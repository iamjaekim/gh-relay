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
	sv                *shareViewState
	jobViews          map[string]*jobViewState
	jobSearch         bool
	jobQueryBefore    string
	jobSearchKey      string
	session           *tuiSession
	detailBusy        bool
	revision          uint64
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
	// focus is the highlighted job of the selected run, in orderJobs order.
	// Arrow keys move it; enter opens its log.
	focus       int
	followFocus bool
	help        bool
	details     bool // opt-in expanded overview
	flash       string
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
	m.session = newTUISession(opts, deps)
	m.load = m.session.load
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
		m.restoreJobFocus()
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
	return newTUISession(opts, deps).load(selectedID)
}
func (m *tuiModel) Init() tea.Cmd {
	if m.opts.demo {
		return tea.RequestBackgroundColor
	}
	return tea.Batch(func() tea.Msg { return m.load(0) }, tea.RequestBackgroundColor)
}
func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch x := msg.(type) {
	case copySummaryMsg:
		if m.sv == x.view {
			m.sv.copying = false
			if x.err != nil {
				m.sv.status = x.err.Error()
			} else {
				m.sv.status = "Copied. Review before sharing."
			}
		}
		return m, nil
	case tea.BackgroundColorMsg:
		m.th = newTheme(x.IsDark())
	case tea.WindowSizeMsg:
		m.width = x.Width
		m.height = x.Height
	case tea.KeyboardEnhancementsMsg:
		m.keyDisambiguation = x.SupportsKeyDisambiguation()
	case logsMsg:
		if x.set != nil && x.set.attempt > 0 {
			valid := false
			for _, r := range m.data.out.Runs {
				if r.ID == x.runID && r.Attempt == x.set.attempt && r.Status == x.set.status {
					valid = true
					break
				}
			}
			if !valid {
				return m, nil
			}
		}
		m.logs[x.runID] = x.set
		if m.lv != nil && m.lv.runID == x.runID {
			m.positionAtPrimary()
			if m.lv.query != "" {
				m.refreshMatches()
			}
		}
	case detailMsg:
		m.detailBusy = false
		m.applyDetail(x)
		return m, tea.Batch(m.nextDetail(), tea.Batch(m.attributionCmds()...))
	case attrMsg:
		m.applyAttr(x)
	case tea.PasteMsg:
		if m.jobSearch && m.lv == nil && m.rv == nil && !m.help {
			m.appendJobQuery(x.Content)
		}
		return m, nil
	case tea.KeyPressMsg:
		if m.sv != nil {
			return m.updateShare(x)
		}
		m.flash = ""
		if m.jobSearch && m.lv == nil && m.rv == nil && !m.help {
			return m.updateJobSearch(x)
		}
		if m.help {
			return m.updateHelp(x)
		}
		if x.String() == "?" && (m.lv == nil || !m.lv.searching) {
			m.help = true
			return m, nil
		}
		if m.rv != nil {
			return m.updateRange(x)
		}
		if m.lv != nil {
			return m.updateLog(x)
		}
		return m.updateOverview(x)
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
			m.rememberJobFocus()
			m.revision++
			m.data = x.data
			m.seedLogs()
			m.err = ""
			m.selected = 0
			kept := false
			for i, r := range m.runs() {
				if r.ID == old {
					m.selected = i
					kept = true
					break
				}
			}
			if !kept {
				m.focus = 0
			}
			m.restoreJobFocus()
			m.pruneJobViews()
		}
		if m.opts.demo {
			return m, nil
		}
		var attrCmds []tea.Cmd
		attrCmds = append(attrCmds, m.nextDetail())
		if x.err == nil {
			attrCmds = append(attrCmds, m.attributionCmds()...)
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
