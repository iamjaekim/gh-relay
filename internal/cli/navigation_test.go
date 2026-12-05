package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/model"
)

func key(m *tuiModel, code rune, text ...string) tea.Cmd {
	k := tea.KeyPressMsg{Code: code}
	if len(text) > 0 {
		k.Text = text[0]
	}
	_, cmd := m.Update(k)
	return cmd
}

func twoJobTUI() *tuiModel {
	m := sampleTUI()
	m.data.details[4] = model.RunData{Jobs: []model.Job{
		{ID: 11, Name: "Backend", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 2, Name: "Test", Status: "completed", Conclusion: "failure"}}},
		{ID: 12, Name: "Frontend", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 3, Name: "Lint", Status: "completed", Conclusion: "failure"}}},
		{ID: 13, Name: "Docs", Status: "completed", Conclusion: "success"},
	}}
	return m
}

func focusedRow(t *testing.T, m *tuiModel) string {
	t.Helper()
	for _, l := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if strings.HasPrefix(l, "▸ ") {
			return l
		}
	}
	t.Fatal("no focused job row")
	return ""
}

func TestArrowsMoveVisibleJobFocus(t *testing.T) {
	m := twoJobTUI()
	key(m, 'f', "f") // Show all, including the passing Docs job.
	if r := focusedRow(t, m); !strings.Contains(r, "Backend") {
		t.Fatal(r)
	}
	key(m, tea.KeyDown)
	if r := focusedRow(t, m); !strings.Contains(r, "Frontend") {
		t.Fatal(r)
	}
	key(m, 'j', "j")
	key(m, tea.KeyDown) // stops at the last job instead of wrapping
	if r := focusedRow(t, m); !strings.Contains(r, "Docs") || m.focus != 2 {
		t.Fatal(r)
	}
	key(m, tea.KeyUp)
	key(m, 'k', "k")
	if m.focus != 0 {
		t.Fatal(m.focus)
	}
	footer := ansi.Strip(m.footer(m.runs()))
	for _, want := range []string{"enter open log", "↑↓ job", "←→ run", "? keys"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("missing %q in %q", want, footer)
		}
	}
}

func TestEnterOpensFocusedJobLog(t *testing.T) {
	m := twoJobTUI()
	d := m.data.details[4]
	d.Logs = []model.Log{
		{JobID: 11, Step: 2, Source: "step", Complete: true, Lines: []string{"backend 1", "backend 2", "backend 3"}},
		{JobID: 12, Step: 3, Source: "step", Complete: true, Lines: []string{"frontend lint error"}},
	}
	m.logs[4] = buildLogSet(d)
	key(m, tea.KeyDown)
	if cmd := key(m, tea.KeyEnter); cmd != nil || m.lv == nil {
		t.Fatal("enter must open the cached log")
	}
	if got := m.logs[4].rows[m.lv.offset].text; !strings.Contains(got, "Frontend") {
		t.Fatalf("log opened at %q, want the Frontend section", got)
	}
	key(m, tea.KeyLeft)
	if m.lv != nil {
		t.Fatal("left must go back from logs")
	}
	key(m, 'f', "f") // Show all after returning from the log.
	key(m, tea.KeyDown)
	key(m, tea.KeyEnter)
	if m.lv != nil || !strings.Contains(ansi.Strip(m.View().Content), "Docs passed, so there is no failure log") {
		t.Fatal("enter on a passing job must explain instead of doing nothing")
	}
	key(m, tea.KeyDown) // any key clears the note
	if strings.Contains(ansi.Strip(m.View().Content), "no failure log") {
		t.Fatal("stale note")
	}
}

func TestEnterLoadsLogsWhenNotCached(t *testing.T) {
	m := twoJobTUI()
	if cmd := key(m, tea.KeyEnter); cmd == nil || m.lv == nil || m.lv.jobID != 11 {
		t.Fatal("enter must start loading the focused job's log")
	}
}

func TestArrowsInLogSearchJumpBetweenMatches(t *testing.T) {
	m := sampleTUI()
	m.logs[4] = buildLogSet(model.RunData{Jobs: []model.Job{{ID: 1, Name: "Backend"}}, Logs: []model.Log{{JobID: 1, Source: "job", Complete: true, Lines: []string{"x", "boom one", "y", "boom two"}}}})
	m.lv = &logViewState{runID: 4, positioned: true}
	key(m, '/', "/")
	for _, r := range "boom" {
		key(m, r, string(r))
	}
	key(m, tea.KeyDown)
	if m.lv.searching || m.lv.cur != 0 {
		t.Fatalf("down must finish typing and go to the first match: %+v", m.lv)
	}
	key(m, tea.KeyDown)
	key(m, tea.KeyUp)
	if m.lv.offset < 0 || m.lv == nil {
		t.Fatal("lost log view")
	}
	key(m, '/', "/")
	key(m, '?', "?")
	if m.help || m.lv.query != "?" {
		t.Fatal("? while typing is part of the query")
	}
}

func TestHelpListsKeysAndCloses(t *testing.T) {
	for _, dim := range [][2]int{{80, 24}, {120, 40}, {35, 10}} {
		m := sampleTUI()
		m.width, m.height = dim[0], dim[1]
		key(m, '?', "?")
		v := ansi.Strip(m.View().Content)
		lines := strings.Split(v, "\n")
		if len(lines) > dim[1] || !m.help || !strings.Contains(v, "KEYS") {
			t.Fatal(v)
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > dim[0] {
				t.Fatalf("overflow %q", l)
			}
		}
		if dim[1] >= 24 && !strings.Contains(v, "open the highlighted job's log") {
			t.Fatal(v)
		}
		key(m, tea.KeyEscape)
		if m.help {
			t.Fatal("esc must close help")
		}
	}
}

func TestRangeViewLeftGoesBack(t *testing.T) {
	m := sampleTUI()
	m.rv = &rangeViewState{runID: 4}
	key(m, tea.KeyLeft)
	if m.rv != nil {
		t.Fatal("left must leave the range view")
	}
}

func TestDemoArrowEnterEscFlow(t *testing.T) {
	m := newTUIModel(options{demo: true}, offlineDeps(t))
	key(m, 'f', "f") // Demo starts with only its failed job visible.
	m.width, m.height = 80, 24
	if r := focusedRow(t, m); !strings.Contains(r, "API (test)") {
		t.Fatal(r)
	}
	key(m, tea.KeyDown)
	if r := focusedRow(t, m); !strings.Contains(r, "Web (build)") {
		t.Fatal(r)
	}
	key(m, tea.KeyEnter)
	if v := ansi.Strip(m.View().Content); m.lv != nil || !strings.Contains(v, "Web (build) passed") || strings.Contains(v, "Press o") {
		t.Fatal(v)
	}
	key(m, tea.KeyUp)
	if cmd := key(m, tea.KeyEnter); cmd != nil || m.lv == nil {
		t.Fatal("demo log must open from enter without loading")
	}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "MongoServerSelectionError") {
		t.Fatal(v)
	}
	key(m, tea.KeyEscape)
	if m.lv != nil {
		t.Fatal("esc must return to the first screen")
	}
}
