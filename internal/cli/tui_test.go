package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func sampleTUI() *tuiModel {
	m := newTUIModel(options{}, fakeDeps("t"))
	m.details = true // legacy assertions exercise the expanded overview
	m.loaded = true
	m.loading = false
	m.data = tuiData{out: Output{Resolution: model.Resolution{Target: model.Target{Owner: "octo", Repo: "app", SHA: "abcdef12345", Branch: "feature"}, Verdict: model.VerdictFailed, Runs: []model.Run{{ID: 4, Number: 30, Attempt: 1, Workflow: "CI", Status: "completed", Conclusion: "failure", URL: "https://github.com/octo/app/actions/runs/4"}, {ID: 3, Number: 29, Attempt: 1, Workflow: "build", Status: "completed", Conclusion: "success"}}, OtherChecks: []model.Check{{Name: "Security", State: "failure", URL: "https://github.com/octo/app"}}}, Evidence: []model.RunEvidence{{RunID: 4, Evidence: model.Evidence{Strength: model.StrengthMedium, Coverage: "full", Reason: "specific failure", Primary: &model.Candidate{Job: "Backend", StepName: "Test", Text: "MongoServerSelectionError: missing driver", Source: "step", Line: 13}}}}}, details: map[int64]model.RunData{4: {Jobs: []model.Job{{Name: "Backend", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Name: "Test", Status: "completed", Conclusion: "failure"}}}}}}, errors: map[int64]string{}}
	return m
}
func TestTUIAtTerminalSizes(t *testing.T) {
	for _, dim := range [][2]int{{80, 24}, {120, 40}, {35, 10}} {
		t.Run(fmt.Sprint(dim), func(t *testing.T) {
			m := sampleTUI()
			m.width = dim[0]
			m.height = dim[1]
			v := m.View()
			if !v.AltScreen {
				t.Fatal("must use alternate screen")
			}
			lines := strings.Split(v.Content, "\n")
			if len(lines) > dim[1] {
				t.Fatalf("height %d", len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > dim[0] {
					t.Fatalf("overflow width %d: %q", ansi.StringWidth(l), l)
				}
			}
			plain := ansi.Strip(v.Content)
			if !strings.Contains(plain, "MongoServerSelectionError") || !strings.Contains(plain, "FAILED") || !strings.Contains(plain, "q quit") {
				t.Fatalf("missing first-screen essentials %q", plain)
			}
			if dim[0] >= 110 && !strings.Contains(plain, "RUNS · this commit") {
				t.Error("missing recent runs")
			}
		})
	}
}
func TestTUIKeySelectionAndRefreshError(t *testing.T) {
	m := sampleTUI()
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.selected != 1 {
		t.Fatal(m.selected)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.selected != 0 {
		t.Fatal(m.selected)
	}
	_, cmd := m.Update(snapshotMsg{err: errors.New("network failed")})
	if cmd == nil || !strings.Contains(m.View().Content, "last successful snapshot") {
		t.Fatal("missing stale/error indication")
	}
	if !strings.Contains(m.View().Content, "MongoServerSelectionError") {
		t.Fatal("lost previous snapshot")
	}
}
func TestTUIEscapesUntrustedData(t *testing.T) {
	m := sampleTUI()
	m.data.out.Evidence[0].Evidence.Primary.Text = "evil\x1b]52;c;c2VjcmV0\x07message\x1b[2J\nBAD\r"
	v := ansi.Strip(m.View().Content)
	if strings.Contains(v, "\x1b") || strings.Contains(v, "\r") || !strings.Contains(v, "evilmessage BAD") {
		t.Fatalf("unsafe screen %q", v)
	}
}
func TestRunningFailedStepEvidence(t *testing.T) {
	deps := fakeDeps("t")
	a := api()
	a["repos/octo/app/actions/runs?head_sha=abc1234567&per_page=100"] = `{"workflow_runs":[{"id":1,"name":"CI","run_number":3,"run_attempt":1,"event":"push","status":"in_progress","head_sha":"abc1234567"}]}`
	a["repos/octo/app/actions/runs/1/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"id":5,"run_id":1,"run_attempt":1,"name":"test","status":"in_progress","steps":[{"number":1,"name":"test","status":"completed","conclusion":"failure"},{"number":2,"name":"cleanup","status":"in_progress"}]}]}`
	deps.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	deps.NewRaw = func(string) (fetch.Downloader, error) {
		return fakeRaw{"repos/octo/app/actions/jobs/5/steps/1/logs": []byte("x_test.go:9: expected 2 got 1\n")}, nil
	}
	snap := loadTUI(options{}, deps, 0)
	if snap.err != nil || snap.data.out.Verdict != model.VerdictRunning || len(snap.data.out.Evidence) != 1 || snap.data.out.Evidence[0].Evidence.Primary == nil {
		t.Fatalf("missing live failed step: %+v", snap)
	}
	m := sampleTUI()
	m.data = snap.data
	if !strings.Contains(m.View().Content, "expected 2 got 1") || !strings.Contains(m.View().Content, "log not available yet") {
		t.Fatalf("screen: %s", m.View().Content)
	}
}
func TestNoRunNeverShowsHistoryAsCurrent(t *testing.T) {
	m := sampleTUI()
	m.data.out.Verdict = model.VerdictNoRun
	m.data.out.Runs = nil
	m.data.out.History = &model.Run{Workflow: "CI", Number: 9, HeadSHA: "older-sha", Conclusion: "failure"}
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "NO RUN") || !strings.Contains(v, "Previous run (not this commit)") || strings.Contains(v, "FAILURE EVIDENCE") {
		t.Fatal(v)
	}
}
func TestStableSelectionAfterRefresh(t *testing.T) {
	m := sampleTUI()
	m.selected = 1
	d := m.data
	d.out.Runs = []model.Run{m.data.out.Runs[1], m.data.out.Runs[0]}
	m.Update(snapshotMsg{data: d})
	if m.runs()[m.selected].ID != 3 {
		t.Fatal("selection changed")
	}
	m.Update(tickMsg{generation: m.generation})
	if !m.loading {
		t.Fatal("refresh not started")
	}
}

func TestTUIGraceThenNoRun(t *testing.T) {
	m := sampleTUI()
	d := m.data
	d.out.Verdict = model.VerdictNoRun
	d.out.Runs = nil
	d.out.Target.Local.SkipCI = false
	d.out.Target.Local.Unpushed = false
	d.out.NoRunGrace = true
	d.out.Notes = []string{"No workflow run for abcdef1 yet."}
	for i := 0; i < 3; i++ {
		m.Update(snapshotMsg{data: d})
		v := ansi.Strip(m.View().Content)
		if !strings.Contains(v, "CHECKING CI") || !strings.Contains(v, "No workflow run for abcdef1 yet") {
			t.Fatal(v)
		}
	}
	m.Update(snapshotMsg{data: d})
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "NO RUN") || !strings.Contains(v, "No workflow run for abcdef1 yet") {
		t.Fatal(v)
	}
}
func TestStaleRefreshTimerIgnored(t *testing.T) {
	m := sampleTUI()
	m.generation = 5
	_, cmd := m.Update(tickMsg{generation: 4})
	if cmd != nil || m.loading {
		t.Fatal("old timer should not start a duplicate fetch")
	}
}
func TestSelectFourthFailedRunFetchesEvidence(t *testing.T) {
	deps := fakeDeps("t")
	a := api()
	p := "repos/octo/app/actions/runs?head_sha=abc1234567&per_page=100"
	a[p] = `{"workflow_runs":[{"id":1,"name":"CI1","run_number":1,"run_attempt":1,"event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567"},{"id":2,"name":"CI2","run_number":2,"run_attempt":1,"event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567"},{"id":3,"name":"CI3","run_number":3,"run_attempt":1,"event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567"},{"id":4,"name":"CI4","run_number":4,"run_attempt":1,"event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567"}]}`
	a["repos/octo/app/actions/runs/4/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"id":5,"run_id":4,"run_attempt":1,"name":"test","status":"completed","conclusion":"failure","steps":[{"number":1,"name":"test","status":"completed","conclusion":"failure"}]}]}`
	deps.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	deps.NewRaw = func(string) (fetch.Downloader, error) {
		return fakeRaw{"repos/octo/app/actions/jobs/5/steps/1/logs": []byte("x_test.go:9: expected 2 got 1\n")}, nil
	}
	snap := loadTUI(options{}, deps, 4)
	if snap.err != nil {
		t.Fatal(snap.err)
	}
	found := false
	for _, e := range snap.data.out.Evidence {
		if e.RunID == 4 && e.Evidence.Primary != nil && strings.Contains(e.Evidence.Primary.Text, "expected 2 got 1") {
			found = true
		}
	}
	if !found {
		t.Fatal("selected fourth failed run evidence not loaded")
	}
}
func TestScrollingKeepsHeadingAndCanRevealChecks(t *testing.T) {
	m := sampleTUI()
	m.height = 8
	m.data.out.Notes = []string{"late-note-marker"}
	if strings.Contains(m.View().Content, "late-note-marker") {
		t.Fatal("expected detail below fold")
	}
	for i := 0; i < 10; i++ {
		m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "late-note-marker") || !strings.Contains(v, "FAILED") || !strings.Contains(v, "q quit") {
		t.Fatal(v)
	}
}

func TestExistingRunOverridesLocalUnpushedGuess(t *testing.T) {
	m := sampleTUI()
	m.data.out.Target.Local.Unpushed = true
	if strings.Contains(m.View().Content, "HEAD may not be pushed") {
		t.Fatal("a matching run proves CI saw that commit")
	}
	m.data.out.Runs = nil
	m.data.out.Verdict = model.VerdictNoRun
	if !strings.Contains(m.View().Content, "HEAD may not be pushed") {
		t.Fatal("missing warning when no run")
	}
}

func TestCurrentRunFooter(t *testing.T) {
	for _, tc := range []struct {
		count, selected int
		want, absent    []string
	}{
		{0, 0, []string{"q quit", "? keys", "no run to open"}, []string{"enter open log", "/ logs", "o GitHub", "←→ run", "pgdn"}},
		{1, 0, []string{"q quit", "? keys", "enter open log", "/ logs", "o GitHub"}, []string{"←→ run", "↑↓ job", "pgdn"}},
		{2, 0, []string{"enter open log", "←→ run"}, nil},
		{2, 1, []string{"←→ run"}, []string{"enter open log"}},
	} {
		m := sampleTUI()
		m.data.out.Runs = m.data.out.Runs[:tc.count]
		m.selected = tc.selected
		if tc.count == 0 {
			m.data.out.Verdict = model.VerdictNoRun
		}
		rows := strings.Split(ansi.Strip(m.View().Content), "\n")
		footer := rows[len(rows)-1]
		for _, h := range tc.want {
			if !strings.Contains(footer, h) {
				t.Errorf("%+v: missing %q in %q", tc, h, footer)
			}
		}
		for _, h := range tc.absent {
			if strings.Contains(footer, h) {
				t.Errorf("%+v: unexpected %q in %q", tc, h, footer)
			}
		}
	}
	m := sampleTUI()
	for range 30 {
		m.data.out.Notes = append(m.data.out.Notes, "Overflowing detail")
	}
	if v := m.View().Content; !strings.Contains(v, "pgdn") || strings.Contains(v, "pgup") {
		t.Fatal(v)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if v := m.View().Content; !strings.Contains(v, "pgup") || m.scroll == 0 {
		t.Fatal(v)
	}
}

func TestMergedPRContextNoRunScreen(t *testing.T) {
	m := sampleTUI()
	m.data.out.Verdict = model.VerdictNoRun
	m.data.out.Runs = nil
	m.data.out.MergedPRChecks = &model.MergedPRChecks{Number: 68, HeadSHA: "405ae421234", SkipCI: true, Checks: []model.Check{}}
	v := ansi.Strip(m.View().Content)
	for _, want := range []string{"NO RUN", "not this commit", "PR #68 on 405ae42", "[skip ci]"} {
		if !strings.Contains(v, want) {
			t.Fatal(v)
		}
	}
	if strings.Contains(v, "FAILURE EVIDENCE") {
		t.Fatal(v)
	}
}
