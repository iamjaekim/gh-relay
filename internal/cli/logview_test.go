package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func fixtureRun(t *testing.T, name string) model.RunData {
	t.Helper()
	dir := filepath.Join("..", "evidence", "testdata", name)
	var meta struct {
		Run  model.Run      `json:"run"`
		Jobs []model.Job    `json:"jobs"`
		Logs []model.Log    `json:"logs"`
		Gaps []model.LogGap `json:"gaps"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &meta); err != nil {
		t.Fatal(err)
	}
	d := model.RunData{Run: meta.Run, Jobs: meta.Jobs, Gaps: meta.Gaps}
	for _, lg := range meta.Logs {
		body, err := os.ReadFile(filepath.Join(dir, "logs", fmt.Sprintf("%d_%d_%s.log", lg.JobID, lg.Step, lg.Source)))
		if err != nil {
			t.Fatal(err)
		}
		lg.Lines = fetch.Lines(body)
		d.Logs = append(d.Logs, lg)
	}
	return d
}

// logModel builds a TUI model whose selected run has the fixture's logs loaded.
func logModel(t *testing.T, d model.RunData) *tuiModel {
	m := newTUIModel(options{}, fakeDeps("t"))
	m.loaded, m.width, m.height = true, 100, 30
	ev := evidence.Analyze(d)
	r := d.Run
	r.Status, r.Conclusion = "completed", "failure"
	m.data = tuiData{out: Output{Resolution: model.Resolution{Verdict: model.VerdictFailed, Runs: []model.Run{r}},
		Evidence: []model.RunEvidence{{RunID: r.ID, Evidence: ev}}}, details: map[int64]model.RunData{}, errors: map[int64]string{}}
	m.logs[r.ID] = buildLogSet(d)
	m.lv = &logViewState{runID: r.ID}
	m.positionAtPrimary()
	return m
}

func screen(m *tuiModel) string { return ansi.Strip(m.View().Content) }

func TestLogViewOpensAtPrimaryEvidence(t *testing.T) {
	d := fixtureRun(t, "sample-ci30-jest-mongo")
	m := logModel(t, d)
	v := screen(m)
	if !strings.Contains(v, "▶") || !strings.Contains(v, "MongoServerSelectionError") {
		t.Fatalf("log view did not open at primary evidence:\n%s", v)
	}
	if m.lv.offset == 0 {
		t.Fatal("opened at line 1, want the evidence")
	}
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) > m.height {
		t.Fatalf("height %d > %d", len(lines), m.height)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > m.width {
			t.Fatalf("overflow %q", l)
		}
	}
}

func TestSearchIsCaseInsensitiveAndNavigates(t *testing.T) {
	m := logModel(t, fixtureRun(t, "sample-ci30-jest-mongo"))
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "mongoserverselectionerror" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if len(m.lv.matches) == 0 {
		t.Fatal("case-insensitive search found nothing")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.lv.cur != 0 && m.lv.cur < 0 {
		t.Fatal("enter did not select a match")
	}
	first := m.lv.cur
	m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if len(m.lv.matches) > 1 && m.lv.cur == first {
		t.Fatal("n did not advance")
	}
	m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	if m.lv.cur != first {
		t.Fatalf("N did not go back: %d vs %d", m.lv.cur, first)
	}
	if !strings.Contains(screen(m), fmt.Sprintf("/%d matches", len(m.lv.matches))) {
		t.Fatalf("missing match count:\n%s", screen(m))
	}
}

func TestNoMatchesVersusNothingToSearch(t *testing.T) {
	m := logModel(t, fixtureRun(t, "sample-ci30-jest-mongo"))
	m.lv.query = "zz-not-in-this-log"
	m.refreshMatches()
	if !strings.Contains(screen(m), "no matches for") {
		t.Fatal(screen(m))
	}
	pass := fixtureRun(t, "sample-ci31-pass")
	m2 := logModel(t, pass)
	if v := screen(m2); !strings.Contains(v, "Nothing to search") || strings.Contains(v, "no matches") {
		t.Fatal(v)
	}
}

func TestFoldingKeepsLineNumbersAndPartialLabel(t *testing.T) {
	d := model.RunData{Run: model.Run{ID: 9}, Jobs: []model.Job{{ID: 1, Name: "test (3.11)", Steps: []model.Step{{Number: 4, Name: "pytest"}}}, {ID: 2, Name: "test (3.12)", Steps: []model.Step{{Number: 4, Name: "pytest"}}}},
		Logs: []model.Log{
			{JobID: 1, Step: 4, Source: "step", Complete: false, Lines: []string{"start", "retrying", "retrying", "retrying", "FAILED a.py::t"}},
			{JobID: 2, Step: 4, Source: "step", Complete: true, Lines: []string{"FAILED a.py::t"}},
		}}
	set := buildLogSet(d)
	folded := false
	for _, r := range set.rows {
		if r.repeat == 3 && r.first == 2 && r.last == 4 {
			folded = true
		}
	}
	if !folded || !strings.Contains(set.rows[0].text, "partial") || !strings.Contains(set.rows[0].text, "lines 1–5") {
		t.Fatalf("rows %+v", set.rows)
	}
	if got := len(set.search("FAILED")); got != 2 {
		t.Fatalf("matches = %d", got)
	}
	m := logModel(t, d)
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.lv.offset != set.sections[1].startRow && m.lv.offset != set.sections[0].startRow {
		t.Fatalf("tab offset %d", m.lv.offset)
	}
	if v := screen(m); !strings.Contains(v, "partial: test (3.11) › pytest") {
		t.Fatal(v)
	}
}

func TestLargeLogStaysResponsive(t *testing.T) {
	lines := make([]string, 300000)
	for i := range lines {
		lines[i] = fmt.Sprintf("2026 step %d ok building package number %d", i%97, i)
	}
	lines[250000] = "Error: needle in a very large log"
	d := model.RunData{Run: model.Run{ID: 7}, Jobs: []model.Job{{ID: 1, Name: "build", Steps: []model.Step{{Number: 2, Name: "make"}}}},
		Logs: []model.Log{{JobID: 1, Step: 2, Source: "step", Complete: true, Lines: lines}}}
	m := logModel(t, d)
	start := time.Now()
	m.lv.query = "NEEDLE"
	m.refreshMatches()
	m.jump(1)
	search := time.Since(start)
	start = time.Now()
	v := screen(m)
	render := time.Since(start)
	if len(m.lv.matches) != 1 || !strings.Contains(v, "needle in a very large log") {
		t.Fatalf("matches=%d\n%s", len(m.lv.matches), v)
	}
	// Generous bounds: catch accidental full-log rendering, not machine noise.
	if search > time.Second || render > 200*time.Millisecond {
		t.Fatalf("search %v render %v", search, render)
	}
	t.Logf("300k lines: search %v, render %v", search, render)
}

func TestOpenLogsFromFirstScreenAndCompareAttempts(t *testing.T) {
	deps := fakeDeps("t")
	a := api()
	jobs := func(at int) string {
		return fmt.Sprintf(`{"total_count":1,"jobs":[{"id":%d,"run_id":1,"run_attempt":%d,"name":"test","status":"completed","conclusion":"failure","steps":[{"number":3,"name":"go test","status":"completed","conclusion":"failure"}]}]}`, 10+at, at)
	}
	a["repos/octo/app/actions/runs/1/attempts/2/jobs?per_page=100&page=1"] = jobs(2)
	a["repos/octo/app/actions/runs/1/attempts/1/jobs?per_page=100&page=1"] = jobs(1)
	deps.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	deps.NewRaw = func(string) (fetch.Downloader, error) {
		return fakeRaw{
			"repos/octo/app/actions/jobs/12/steps/3/logs": []byte("x_test.go:9: want 2 got 1\n"),
			"repos/octo/app/actions/jobs/11/steps/3/logs": []byte("x_test.go:9: want 2 got 1\n"),
		}, nil
	}
	m := newTUIModel(options{}, deps)
	m.loaded, m.width, m.height = true, 100, 30
	r := model.Run{ID: 1, Number: 3, Attempt: 2, Workflow: "CI", Status: "completed", Conclusion: "failure"}
	cur := model.RunData{Run: r, Jobs: []model.Job{{ID: 12, Name: "test", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 3, Name: "go test", Status: "completed", Conclusion: "failure"}}}},
		Logs: []model.Log{{JobID: 12, Step: 3, Source: "step", Complete: true, Lines: []string{"x_test.go:9: want 2 got 1"}}}}
	m.data = tuiData{out: Output{Resolution: model.Resolution{Target: model.Target{Host: "github.com", Owner: "octo", Repo: "app"}, Verdict: model.VerdictFailed, Runs: []model.Run{r}},
		Evidence: []model.RunEvidence{{RunID: 1, Evidence: evidence.Analyze(cur)}}}, details: map[int64]model.RunData{}, errors: map[int64]string{}}
	_, cmd := m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	if cmd == nil || m.lv == nil || !m.lv.searching {
		t.Fatal("/ on the first screen should open log search")
	}
	if !strings.Contains(screen(m), "Loading failed-step logs") {
		t.Fatal(screen(m))
	}
	m.Update(cmd())
	v := screen(m)
	if !strings.Contains(v, "attempt 1: same failure signature") || !strings.Contains(v, "want 2 got 1") {
		t.Fatalf("%s", v)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.lv != nil {
		t.Fatal("esc should return to the first screen")
	}
}

func TestSlashStartsFreshSearch(t *testing.T) {
	m := logModel(t, fixtureRun(t, "sample-ci30-jest-mongo"))
	m.lv.query = "mongo"
	m.refreshMatches()
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range "jest" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if m.lv.query != "jest" {
		t.Fatalf("query = %q", m.lv.query)
	}
}
