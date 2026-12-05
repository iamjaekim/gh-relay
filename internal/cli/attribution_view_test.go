package cli

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/attribution"
	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func withDecision(m *tuiModel, d attribution.Decision) {
	m.attr[4] = &attrEntry{attempt: 1, res: &attribution.RunResult{RunID: 4, Summary: d, Jobs: []attribution.JobResult{{Job: "Backend", Decision: d}}}}
}

func sampleRange() *attribution.CompareRange {
	return &attribution.CompareRange{BaseSHA: "4b1d2c3aaaa", HeadSHA: "9e8f7a6bbbb", Status: "ahead", Ahead: 5, Complete: true, FilesComplete: true, FilesInEvidenceComplete: true,
		Commits:         []attribution.Commit{{SHA: "1111111aaaa", Subject: "Bump driver", Author: "Dev"}, {SHA: "2222222bbbb", Subject: "evil\x1b[2J subject"}},
		Files:           []string{"backend/package.json", "README.md"},
		FilesInEvidence: []string{"backend/package.json"}}
}

func plainView(m *tuiModel, w, h int) string {
	m.width, m.height = w, h
	return ansi.Strip(m.View().Content)
}

func TestAttributionChipPerClass(t *testing.T) {
	base := &attribution.Baseline{RunID: 24, RunNumber: 24, SHA: "4b1d2c3", Branch: "main", Job: "Backend", Conclusion: "success"}
	cases := []struct {
		name string
		d    attribution.Decision
		want []string
	}{
		{"new", attribution.Decision{Class: attribution.New, Strength: "medium", Baseline: base, Range: sampleRange()}, []string{"NEW SINCE VERIFIED BASE", "CI #24 on main", "5 commit(s) since", "MEDIUM"}},
		{"also", attribution.Decision{Class: attribution.AlsoOnBase, Strength: "high", Baseline: &attribution.Baseline{RunNumber: 41, Branch: "main", Conclusion: "failure"}}, []string{"ALSO FAILING ON MAIN", "CI #41", "same error", "HIGH"}},
		{"also-differ", attribution.Decision{Class: attribution.AlsoOnBase, Strength: "medium", Reasons: []string{"The observed primary failure signatures differ."}, Baseline: &attribution.Baseline{RunNumber: 41, Branch: "main"}}, []string{"ALSO FAILING ON MAIN", "different error"}},
		{"flaky-attempt", attribution.Decision{Class: attribution.Flaky, Strength: "high", Flaky: &attribution.FlakyEvidence{Source: "attempt", Attempt: 1}}, []string{"FLAKY", "passed on attempt 1", "same commit"}},
		{"flaky-run", attribution.Decision{Class: attribution.Flaky, Strength: "medium", Flaky: &attribution.FlakyEvidence{Source: "run", RunNumber: 59, Event: "push"}}, []string{"FLAKY", "passed in CI #59 (push)"}},
		{"unknown", attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Baseline: base}, []string{"UNKNOWN", "CI #24 passed, but it is not a verified base"}},
		{"unknown-none", attribution.Decision{Class: attribution.Unknown, Strength: "unknown"}, []string{"UNKNOWN", "no earlier run to compare"}},
		{"streak", attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Streak: &attribution.RedStreak{ObservedFailedRuns: 3, OldestRunNumber: 41}}, []string{"UNKNOWN", "failing since CI #41", "at least 3 runs"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, dim := range [][2]int{{80, 24}, {120, 40}} {
				m := sampleTUI()
				withDecision(m, tc.d)
				v := m.View()
				m.width, m.height = dim[0], dim[1]
				v = m.View()
				lines := strings.Split(v.Content, "\n")
				for _, l := range lines {
					if ansi.StringWidth(l) > dim[0] {
						t.Fatalf("%v overflow %q", dim, l)
					}
				}
				// Verdict, evidence and chip all stay above the fold.
				plain := ansi.Strip(v.Content)
				for _, w := range append([]string{"FAILED", "MongoServerSelectionError"}, tc.want...) {
					if !strings.Contains(plain, w) {
						t.Fatalf("%v missing %q in\n%s", dim, w, plain)
					}
				}
			}
		})
	}
}

func TestAttributionLoadingAndErrorNeverHideEvidence(t *testing.T) {
	m := sampleTUI()
	m.attr[4] = &attrEntry{attempt: 1, loading: true}
	if p := plainView(m, 80, 24); !strings.Contains(p, "checking history") || !strings.Contains(p, "MongoServerSelectionError") {
		t.Fatal(p)
	}
	m.applyAttr(attrMsg{runID: 4, attempt: 1, err: "history unavailable"})
	if p := plainView(m, 80, 24); !strings.Contains(p, "history unavailable") || !strings.Contains(p, "MongoServerSelectionError") || strings.Contains(p, "c range") {
		t.Fatal(p)
	}
}

func TestStaleAttemptResultIsIgnored(t *testing.T) {
	m := sampleTUI()
	m.attr[4] = &attrEntry{attempt: 2, loading: true}
	m.applyAttr(attrMsg{runID: 4, attempt: 1, res: &attribution.RunResult{Summary: attribution.Decision{Class: attribution.New}}})
	if !m.attr[4].loading || m.attr[4].res != nil {
		t.Fatal("older attempt overwrote newer state")
	}
}

func TestSnapshotStartsOneHistoryCheckPerAttempt(t *testing.T) {
	m := sampleTUI()
	calls := 0
	m.attribute = func(tg model.Target, r model.Run, re model.RunEvidence) attrMsg {
		calls++
		return attrMsg{runID: r.ID, attempt: r.Attempt, res: &attribution.RunResult{RunID: r.ID, Summary: attribution.Decision{Class: attribution.Unknown, Strength: "unknown"}}}
	}
	data := m.data
	data.out.Evidence[0].Jobs = []model.Job{{Name: "Backend", Status: "completed", Conclusion: "failure"}}
	for i := 0; i < 2; i++ {
		_, cmd := m.Update(snapshotMsg{data: data})
		runCmd(m, cmd)
	}
	if calls != 1 || m.attr[4] == nil || m.attr[4].loading || m.attr[4].res == nil {
		t.Fatalf("calls=%d entry=%+v", calls, m.attr[4])
	}
	// A new attempt of the same run is checked again.
	data.out.Runs[0].Attempt = 2
	_, cmd := m.Update(snapshotMsg{data: data})
	runCmd(m, cmd)
	if calls != 2 || m.attr[4].attempt != 2 {
		t.Fatalf("calls=%d", calls)
	}
}

// runCmd executes batched commands but skips timers.
func runCmd(m *tuiModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				runCmd(m, c)
			}
			return
		}
		if _, ok := msg.(attrMsg); ok {
			m.Update(msg)
		}
	case <-timeout():
	}
}

func TestRangeViewListsEvidenceFilesFirstAndEscapes(t *testing.T) {
	m := sampleTUI()
	withDecision(m, attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Baseline: &attribution.Baseline{RunNumber: 24, Branch: "main", Conclusion: "success"}, Range: sampleRange(), Reasons: []string{"The relevant base commit could not be verified."}})
	m.width, m.height = 80, 24
	if p := ansi.Strip(m.View().Content); !strings.Contains(p, "c range") {
		t.Fatalf("footer must offer c when a range exists: %s", p)
	}
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if m.rv == nil {
		t.Fatal("c did not open the range")
	}
	p := plainView(m, 80, 24)
	for _, w := range []string{"RANGE", "4b1d2c3", "9e8f7a6", "5 commit(s) ahead, 0 behind", "Context, not cause", "FILES IN EVIDENCE", "backend/package.json", "COMMITS (2)", "Bump driver", "README.md", "esc back"} {
		if !strings.Contains(p, w) {
			t.Fatalf("missing %q in\n%s", w, p)
		}
	}
	if strings.Index(p, "backend/package.json") > strings.Index(p, "COMMITS") || strings.Contains(m.View().Content, "\x1b[2J") {
		t.Fatalf("order or escaping wrong:\n%s", p)
	}
	for _, l := range strings.Split(m.View().Content, "\n") {
		if ansi.StringWidth(l) > 80 {
			t.Fatalf("overflow %q", l)
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.rv != nil || !strings.Contains(plainView(m, 80, 24), "MongoServerSelectionError") {
		t.Fatal("esc did not return to evidence")
	}
}

func TestChipReplacesNotComparedLimit(t *testing.T) {
	m := sampleTUI()
	m.data.out.Evidence[0].Evidence.Limits = []string{evidence.NotComparedLimit}
	if p := plainView(m, 80, 24); !strings.Contains(p, evidence.NotComparedLimit) {
		t.Fatal("limit must show before history is checked")
	}
	m.attr[4] = &attrEntry{attempt: 1, loading: true}
	if p := plainView(m, 80, 24); !strings.Contains(p, evidence.NotComparedLimit) {
		t.Fatal("limit must stay while loading")
	}
	m.applyAttr(attrMsg{runID: 4, attempt: 1, err: "history unavailable"})
	if p := plainView(m, 80, 24); !strings.Contains(p, evidence.NotComparedLimit) {
		t.Fatal("limit must stay when history failed")
	}
	withDecision(m, attribution.Decision{Class: attribution.Unknown, Strength: "unknown"})
	if p := plainView(m, 80, 24); strings.Contains(p, evidence.NotComparedLimit) {
		t.Fatal("chip answers the comparison; drop the stale limit")
	}
}

func TestNoRangeNoCKey(t *testing.T) {
	m := sampleTUI()
	withDecision(m, attribution.Decision{Class: attribution.Unknown, Strength: "unknown"})
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if m.rv != nil || strings.Contains(plainView(m, 120, 40), "c range") {
		t.Fatal("c must be absent without a range")
	}
}

func TestChipReadableWithoutColor(t *testing.T) {
	m := sampleTUI()
	withDecision(m, attribution.Decision{Class: attribution.Flaky, Strength: "high", Flaky: &attribution.FlakyEvidence{Source: "attempt", Attempt: 1}})
	p := plainView(m, 80, 24)
	if !strings.Contains(p, " FLAKY ") || !strings.Contains(p, "HIGH") {
		t.Fatal(fmt.Sprintf("chip must read as words: %s", p))
	}
}

func timeout() <-chan time.Time { return time.After(200 * time.Millisecond) }
