package cli

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"testing"
)

func TestSimpleFirstScreenKeepsFocusOnFailure(t *testing.T) {
	for _, dim := range [][2]int{{80, 24}, {120, 40}, {60, 20}} {
		m := sampleTUI()
		m.details = false
		m.width, m.height = dim[0], dim[1]
		m.data.out.OtherChecks = nil
		v := plainScreen(m)
		for _, s := range []string{"FAILED", "SUGGESTED FAILURE", "Backend › Test", "MongoServerSelectionError", "enter  open Backend log", "d details"} {
			if !strings.Contains(v, s) {
				t.Fatalf("%v missing %q:\n%s", dim, s, v)
			}
		}
		for _, s := range []string{"specific failure", "RUNS · this commit", "▮▮▯ MEDIUM", "NEXT"} {
			if strings.Contains(v, s) {
				t.Fatalf("%v clutter %q:\n%s", dim, s, v)
			}
		}
		lines := strings.Split(v, "\n")
		if len(lines) > dim[1] {
			t.Fatal("height", dim)
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > dim[0] {
				t.Fatalf("width %v %q", dim, line)
			}
		}
	}
}
func TestSimpleDetailsCanBeOpenedAndClosed(t *testing.T) {
	m := sampleTUI()
	m.details = false
	m.width, m.height = 120, 40
	key(m, 'd', "d")
	if !m.details {
		t.Fatal("details not opened")
	}
	v := plainScreen(m)
	if !strings.Contains(v, "RUNS · this commit") || !strings.Contains(v, "specific failure") {
		t.Fatal(v)
	}
	key(m, 'd', "d")
	if m.details || strings.Contains(plainScreen(m), "specific failure") {
		t.Fatal("details not closed")
	}
}
func TestSimpleCoverageWarningsStayVisible(t *testing.T) {
	for _, coverage := range []string{"partial", "none"} {
		m := sampleTUI()
		m.details = false
		m.data.out.OtherChecks = nil
		m.width, m.height = 80, 24
		e := &m.data.out.Evidence[0].Evidence
		e.Coverage = coverage
		e.Limits = []string{"Backend: log unavailable (timeout)"}
		v := plainScreen(m)
		if !strings.Contains(v, "Some failure logs are unavailable or incomplete") || !strings.Contains(v, "d for details") {
			t.Fatal(v)
		}
		key(m, 'd', "d")
		if !strings.Contains(plainScreen(m), "timeout") {
			t.Fatal("timeout details missing", plainScreen(m))
		}
	}
}
func TestSimpleFocusedJobActionNeverMislabelsRunEvidence(t *testing.T) {
	m := twoJobTUI()
	m.details = false
	m.width, m.height = 80, 24
	m.data.out.OtherChecks = nil
	d := m.data.details[4]
	d.Logs = []model.Log{{JobID: 11, Step: 2, Source: "step", Complete: true, Lines: []string{"backend error"}}, {JobID: 12, Step: 3, Source: "step", Complete: true, Lines: []string{"frontend error"}}}
	m.logs[4] = buildLogSet(d)
	key(m, tea.KeyDown)
	v := plainScreen(m)
	for _, s := range []string{"SUGGESTED FAILURE  Backend › Test", "▸ ✗ Frontend", "enter  open Frontend log"} {
		if !strings.Contains(v, s) {
			t.Fatalf("missing %q: %s", s, v)
		}
	}
	key(m, tea.KeyEnter)
	if m.lv == nil || m.lv.jobID != 12 {
		t.Fatal("wrong log selected")
	}
}
func TestSimpleStatesAndNoRun(t *testing.T) {
	for _, tc := range []struct{ status, conclusion, want string }{{"completed", "success", "Every job passed"}, {"in_progress", "", "Nothing has failed yet"}, {"completed", "action_required", "until someone approves"}, {"completed", "cancelled", "stopped before finishing"}} {
		m := sampleTUI()
		m.details = false
		m.data.out.OtherChecks = nil
		m.data.out.Evidence = nil
		m.data.out.Runs = []model.Run{{ID: 4, Number: 30, Workflow: "CI", Status: tc.status, Conclusion: tc.conclusion}}
		m.data.details[4] = model.RunData{Jobs: []model.Job{{Name: "Build", Status: "completed", Conclusion: "success"}}}
		if v := plainScreen(m); !strings.Contains(v, tc.want) {
			t.Fatalf("%s: %s", tc.want, v)
		}
	}
	m := sampleTUI()
	m.details = false
	m.data.out.Runs = nil
	m.data.out.Verdict = model.VerdictNoRun
	m.data.out.Notes = []string{"No checks on this commit"}
	if v := plainScreen(m); !strings.Contains(v, "No current workflow runs") || !strings.Contains(v, "No checks on this commit") {
		t.Fatal(v)
	}
}
func TestSimpleNoMatchAndFilterNavigation(t *testing.T) {
	m := twoJobTUI()
	m.details = false
	m.data.out.OtherChecks = nil
	key(m, 's', "s")
	for _, c := range "notfound" {
		key(m, c, string(c))
	}
	key(m, tea.KeyEnter)
	v := plainScreen(m)
	if !strings.Contains(v, "No jobs match") || strings.Contains(v, "enter  open") {
		t.Fatal(v)
	}
	key(m, tea.KeyEscape)
	if !strings.Contains(plainScreen(m), "Backend") {
		t.Fatal("escape did not clear filter")
	}
}

func TestInitialFocusMatchesRecommendedJobAndRefreshPreservesChoice(t *testing.T) {
	m := twoJobTUI()
	m.details = false
	m.data.out.OtherChecks = nil
	p := m.data.out.Evidence[0].Evidence.Primary
	p.JobID = 12
	p.Job = "Frontend"
	p.StepName = "Lint"
	m.restoreJobFocus()
	if m.focus != 1 || !strings.Contains(plainScreen(m), "enter  open Frontend log") {
		t.Fatal("default action does not match recommendation", plainScreen(m))
	}
	key(m, tea.KeyUp)
	m.restoreJobFocus()
	if m.focus != 0 {
		t.Fatal("refresh lost user selection")
	}
}
func TestDetailsEscReturnsToSimple(t *testing.T) {
	m := sampleTUI()
	m.details = false
	key(m, 'd', "d")
	key(m, tea.KeyEscape)
	if m.details {
		t.Fatal("escape must close details")
	}
}
