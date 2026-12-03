package cli

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/model"
)

// Without color (NO_COLOR or a dumb terminal) meaning must survive in glyphs,
// words and layout.
func TestNoColorStaysReadable(t *testing.T) {
	m := sampleTUI()
	m.width, m.height = 80, 24
	plain := ansi.Strip(m.View().Content)
	for _, want := range []string{"▰ RELAY", "FAILED", "octo/app", "✗ CI #30", "Backend › Test", "▮▮▯ MEDIUM", "╭", "JOBS", "✗ Backend", "└ Test", "q quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("missing %q in\n%s", want, plain)
		}
	}
}

func TestEvidenceStaysAboveTheFoldAt80x24(t *testing.T) {
	m := sampleTUI()
	m.width, m.height = 80, 24
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	for i, l := range lines {
		if strings.Contains(l, "MongoServerSelectionError") {
			if i > 8 {
				t.Fatalf("evidence on line %d", i)
			}
			return
		}
	}
	t.Fatal("evidence missing")
}

func TestThemeFollowsTerminalBackground(t *testing.T) {
	m := sampleTUI()
	dark := m.th.fail
	m.Update(tea.BackgroundColorMsg{Color: color.White})
	if m.th.fail == dark {
		t.Fatal("light background must switch palette")
	}
	m.Update(tea.BackgroundColorMsg{Color: color.Black})
	if m.th.fail != dark {
		t.Fatal("dark background must restore dark palette")
	}
}

func TestEveryVerdictHasBadge(t *testing.T) {
	for v, label := range verdictLabel {
		m := sampleTUI()
		m.width, m.height = 80, 24
		m.data.out.Verdict = v
		if v == model.VerdictNoRun {
			m.data.out.Runs = nil
		}
		if first := strings.SplitN(ansi.Strip(m.View().Content), "\n", 2)[0]; !strings.Contains(first, label) {
			t.Errorf("%s: header %q", v, first)
		}
	}
}

func TestFooterHidesLogsWithoutJobs(t *testing.T) {
	m := sampleTUI()
	m.width, m.height = 80, 24
	m.data.details[4] = model.RunData{}
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "l logs") || strings.Contains(v, "/ search") {
		t.Fatal(v)
	}
}

func TestFailedJobsListedFirst(t *testing.T) {
	jobs := orderJobs([]model.Job{{Name: "a", Status: "completed", Conclusion: "success"}, {Name: "b", Status: "completed", Conclusion: "failure"}, {Name: "c", Status: "in_progress"}})
	if jobs[0].Name != "b" || jobs[1].Name != "c" || jobs[2].Name != "a" {
		t.Fatal(jobs)
	}
}

func TestHighlightMarksMatchesOnly(t *testing.T) {
	th := newTheme(true)
	got := th.highlight("Mongo error: mongo down", "mongo error: mongo down", "MONGO")
	if ansi.Strip(got) != "Mongo error: mongo down" || strings.Count(got, "\x1b[") < 4 {
		t.Fatalf("%q", got)
	}
	if th.highlight("abc", "abc", "") != "abc" {
		t.Fatal("empty query must not change text")
	}
}

func TestPendingStepsAreSummarized(t *testing.T) {
	m := sampleTUI()
	m.width, m.height = 120, 40
	m.data.out.Runs[0].Status = "in_progress"
	m.data.details[4] = model.RunData{Jobs: []model.Job{{Name: "Check", Status: "in_progress", Steps: []model.Step{{Name: "Setup", Status: "in_progress"}, {Name: "Test", Status: "pending"}, {Name: "Build", Status: "pending"}}}}}
	v := ansi.Strip(m.View().Content)
	if !strings.Contains(v, "Setup  in_progress") || strings.Contains(v, "Build  pending") || !strings.Contains(v, "+2 pending step(s)") {
		t.Fatal(v)
	}
}
