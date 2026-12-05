package cli

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"testing"
)

func typeJobQuery(m *tuiModel, q string) {
	key(m, 's', "s")
	for _, r := range q {
		key(m, r, string(r))
	}
}
func TestFailedJobsDefaultAndAllToggle(t *testing.T) {
	m := twoJobTUI()
	if len(m.focusJobs()) != 2 || !m.failedOnly() {
		t.Fatal("must default to the two failures")
	}
	if h := m.jobFilterLabel(); !strings.Contains(h, "Failed · 2/3") {
		t.Fatal(h)
	}
	key(m, tea.KeyDown)
	key(m, 'f', "f")
	if len(m.focusJobs()) != 3 || m.focusJobs()[m.focus].ID != 12 {
		t.Fatal("toggle lost the focused job")
	}
	key(m, 'f', "f")
	if len(m.focusJobs()) != 2 || m.focusJobs()[m.focus].ID != 12 {
		t.Fatal("toggle back lost focus")
	}
}
func TestLargeMatrixFilteringIsPresentationOnly(t *testing.T) {
	m := twoJobTUI()
	d := m.data.details[4]
	d.Jobs = nil
	for i := 0; i < 50; i++ {
		c := "success"
		if i == 7 || i == 41 {
			c = "failure"
		}
		d.Jobs = append(d.Jobs, model.Job{ID: int64(100 + i), Name: fmt.Sprintf("test (os-%d)", i), Status: "completed", Conclusion: c})
	}
	m.data.details[4] = d
	if len(m.focusJobs()) != 2 || len(m.data.details[4].Jobs) != 50 {
		t.Fatal("filter mutated data")
	}
	typeJobQuery(m, "OS-41")
	key(m, tea.KeyEnter)
	if len(m.focusJobs()) != 1 || m.focusJobs()[0].ID != 141 {
		t.Fatal("matrix job search failed")
	}
	if !strings.Contains(m.jobFilterLabel(), "1/50") {
		t.Fatal(m.jobFilterLabel())
	}
}
func TestPassingAndRunningJobsAreNotHiddenByDefault(t *testing.T) {
	for _, c := range []string{"success", "in_progress", "queued", "cancelled"} {
		m := twoJobTUI()
		d := m.data.details[4]
		d.Jobs = d.Jobs[2:]
		d.Jobs[0].Conclusion = c
		d.Jobs[0].Status = "completed"
		if c == "in_progress" || c == "queued" {
			d.Jobs[0].Status = c
			d.Jobs[0].Conclusion = ""
		}
		m.data.details[4] = d
		if m.failedOnly() || len(m.focusJobs()) != 1 {
			t.Fatal(c, "empty default")
		}
	}
}
func TestFailedStepInRunningJobAndTimeoutAreFailures(t *testing.T) {
	for _, j := range []model.Job{{Status: "in_progress", Steps: []model.Step{{Status: "completed", Conclusion: "failure"}}}, {Status: "completed", Conclusion: "timed_out"}, {Status: "completed", Conclusion: "startup_failure"}} {
		if !failedJob(j) || !jobHasFailureLog(j) {
			t.Fatal(j)
		}
	}
	if failedJob(model.Job{Status: "completed", Conclusion: "cancelled"}) {
		t.Fatal("cancellation is not failure")
	}
}
func TestFilteredEnterOpensDisplayedJobNotOriginalIndex(t *testing.T) {
	m := twoJobTUI()
	d := m.data.details[4]
	d.Logs = []model.Log{{JobID: 11, Step: 2, Source: "step", Lines: []string{"backend"}}, {JobID: 12, Step: 3, Source: "step", Lines: []string{"frontend"}}}
	m.data.details[4] = d
	m.logs[4] = buildLogSet(d)
	typeJobQuery(m, "FRONT")
	key(m, tea.KeyEnter)
	if m.lv != nil || m.focus != 0 {
		t.Fatal("Enter should apply the query, not open a log")
	}
	key(m, tea.KeyEnter)
	if m.lv == nil || m.lv.jobID != 12 || !strings.Contains(m.logs[4].rows[m.lv.offset].text, "Frontend") {
		t.Fatal("opened the wrong job")
	}
	key(m, tea.KeyEscape)
	if m.jobView().query != "FRONT" {
		t.Fatal("lost query on back")
	}
}
func TestNoMatchCannotOpenUnrelatedLog(t *testing.T) {
	m := twoJobTUI()
	typeJobQuery(m, "nonexistent")
	key(m, tea.KeyEnter)
	if v := plainScreen(m); !strings.Contains(v, "No jobs match") || strings.Contains(m.footer(m.runs()), "enter open") {
		t.Fatal(v)
	}
	key(m, tea.KeyEnter)
	if m.lv != nil {
		t.Fatal("opened unrelated log for empty results")
	}
	key(m, tea.KeyEscape)
	if m.jobView().query != "" || len(m.focusJobs()) != 2 {
		t.Fatal("esc did not clear")
	}
}
func TestJobSearchInputDoesNotTriggerShortcuts(t *testing.T) {
	m := twoJobTUI()
	typeJobQuery(m, "q?f/clso")
	if m.help || m.lv != nil || m.rv != nil || !m.jobSearch || m.jobView().query != "q?f/clso" || !m.failedOnly() {
		t.Fatal("typing triggered a shortcut")
	}
	if v := m.footer(m.runs()); !strings.Contains(v, "jobs>") || strings.Contains(v, "q quit") {
		t.Fatal(v)
	}
	key(m, tea.KeyEscape)
	if m.jobSearch || m.jobView().query != "" {
		t.Fatal("esc must cancel draft query")
	}
	typeJobQuery(m, "Back")
	key(m, tea.KeyEnter)
	typeJobQuery(m, "extra")
	key(m, tea.KeyEscape)
	if m.jobView().query != "Back" {
		t.Fatal("cancel must restore committed query")
	}
}
func TestJobQueryUnicodePasteAndBound(t *testing.T) {
	m := twoJobTUI()
	typeJobQuery(m, "한😀")
	key(m, tea.KeyBackspace)
	if m.jobView().query != "한" {
		t.Fatal("backspace split Unicode")
	}
	m.Update(tea.PasteMsg{Content: "\x1b\nq?"})
	if strings.ContainsAny(m.jobView().query, "\x1b\n") || m.help {
		t.Fatal("unsafe paste or shortcut")
	}
	m.Update(tea.PasteMsg{Content: strings.Repeat("車", 400)})
	if len([]rune(m.jobView().query)) != maxJobQuery {
		t.Fatal("unbounded query")
	}
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if m.jobView().query != "" {
		t.Fatal("ctrl+u failed")
	}
}
func TestJobFocusSurvivesRefreshReorder(t *testing.T) {
	m := twoJobTUI()
	key(m, tea.KeyDown)
	next := m.data
	next.details = map[int64]model.RunData{}
	for id, d := range m.data.details {
		next.details[id] = d
	}
	d := next.details[4]
	d.Jobs = []model.Job{d.Jobs[1], d.Jobs[0], d.Jobs[2]}
	next.details[4] = d
	m.Update(snapshotMsg{data: next})
	if m.focusJobs()[m.focus].ID != 12 || m.focus != 0 {
		t.Fatal("refresh preserved an index instead of job identity")
	}
}
func TestPerRunQueryAndModeAreRestored(t *testing.T) {
	m := twoJobTUI()
	typeJobQuery(m, "Front")
	key(m, tea.KeyEnter)
	key(m, 'f', "f")
	m.selectRun(1)
	if m.jobView().query != "" {
		t.Fatal("query leaked to another run")
	}
	m.selectRun(-1)
	if m.jobView().query != "Front" || m.failedOnly() || m.focusJobs()[m.focus].ID != 12 {
		t.Fatal("run filter/focus not restored")
	}
}
func TestSearchCannotChangeOverallRunningFailureMessage(t *testing.T) {
	m := twoJobTUI()
	m.data.out.Runs[0].Status = "in_progress"
	m.data.out.Runs[0].Conclusion = ""
	m.data.out.Evidence = nil
	typeJobQuery(m, "no-match")
	key(m, tea.KeyEnter)
	if v := plainScreen(m); strings.Contains(v, "Nothing has failed") || !strings.Contains(v, "2 job(s) already failed") {
		t.Fatal(v)
	}
}
func TestFilterLayoutAtSmallAndLargeWidths(t *testing.T) {
	for _, dim := range [][2]int{{80, 24}, {120, 40}, {35, 12}} {
		m := twoJobTUI()
		m.width, m.height = dim[0], dim[1]
		typeJobQuery(m, "no-match")
		v := plainScreen(m)
		for _, line := range strings.Split(v, "\n") {
			if ansi.StringWidth(line) > dim[0] {
				t.Fatal("overflow", line)
			}
		}
		if !strings.Contains(v, "jobs>") {
			t.Fatal("input must stay visible even when scrolled", v)
		}
	}
}
func TestSnapshotReturnsProgressiveCommandAlongsideAttribution(t *testing.T) {
	deps, raw := perfDeps()
	m := newTUIModel(options{}, deps)
	snap := m.load(0)
	_, cmd := m.Update(snap)
	if cmd == nil {
		t.Fatal("no command")
	}
	found := false
	var visit func(tea.Msg)
	visit = func(msg tea.Msg) {
		switch x := msg.(type) {
		case detailMsg:
			found = true
		case tea.BatchMsg:
			for _, c := range x {
				if c != nil {
					if msg := c(); msg != nil {
						switch msg.(type) {
						case tickMsg:
						default:
							visit(msg)
						}
					}
				}
			}
		}
	}
	// Avoid executing the refresh timer: BatchMsg's final command is the Tick.
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatal("expected batch")
	}
	for _, c := range batch[:len(batch)-1] {
		if c != nil {
			visit(c())
		}
	}
	if !found || raw.calls != 2 {
		t.Fatal("progressive command discarded", found, raw.calls)
	}
}

func TestRetryResetsAttemptScopedSearchAndClosesEditor(t *testing.T) {
	m := twoJobTUI()
	typeJobQuery(m, "Front")
	next := m.data
	next.out.Runs = append([]model.Run(nil), next.out.Runs...)
	next.out.Runs[0].Attempt++
	m.Update(snapshotMsg{data: next})
	if m.jobSearch || m.jobView().query != "" {
		t.Fatal("draft query leaked into another attempt")
	}
}
func TestAutomaticFilterShowsAllWhenFailuresDisappear(t *testing.T) {
	m := twoJobTUI()
	m.rememberJobFocus()
	d := m.data.details[4]
	d.Jobs = []model.Job{{ID: 13, Name: "Docs", Status: "completed", Conclusion: "success"}}
	next := m.data
	next.details = map[int64]model.RunData{4: d}
	m.Update(snapshotMsg{data: next})
	if m.failedOnly() || len(m.focusJobs()) != 1 || m.focusJobs()[0].ID != 13 {
		t.Fatal("automatic filter hid a passing run")
	}
}
func TestCtrlCStillQuitsWhileTypingJobQuery(t *testing.T) {
	m := twoJobTUI()
	typeJobQuery(m, "q")
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+c ignored")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ctrl+c did not quit")
	}
}
