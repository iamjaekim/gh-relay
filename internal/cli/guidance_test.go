package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/iamjaekim/gh-relay/internal/model"
)

func plainScreen(m *tuiModel) string { return ansi.Strip(m.View().Content) }

func TestFirstScreenSaysWhatWhereNext(t *testing.T) {
	m := newTUIModel(options{demo: true}, offlineDeps(t))
	m.details = true // legacy guidance moves to expanded details
	m.width, m.height = 80, 24
	v := plainScreen(m)
	for _, want := range []string{"CI #30 failed", "Look here first: API (test) › Test", "MongoServerSelectionError", "line 9 of the step log", "NEXT", "enter  read the full log at this line", "c      see what changed since CI #24"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q in\n%s", want, v)
		}
	}
	for _, jargon := range []string{"coverage", "attempt 1", "base unverified", "Rerun manually"} {
		if strings.Contains(v, jargon) {
			t.Fatalf("unexpected %q in\n%s", jargon, v)
		}
	}
	key(m, 'f', "f") // Reveal the passing demo job.
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if v := plainScreen(m); strings.Contains(v, "enter  read") {
		t.Fatalf("passing job focused, enter has nothing to read:\n%s", v)
	}
}

func TestNextNamesTheFocusedJob(t *testing.T) {
	m := twoJobTUI()
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if v := plainScreen(m); !strings.Contains(v, "read the log of Frontend") {
		t.Fatal(v)
	}
}

func TestPlainSituationWithoutEvidence(t *testing.T) {
	for _, tc := range []struct {
		status, conclusion, want string
	}{
		{"completed", "success", "Every job passed. Nothing to fix on this commit."},
		{"in_progress", "", "Nothing has failed yet. This screen updates by itself."},
		{"completed", "cancelled", "stopped before finishing"},
		{"completed", "action_required", "until someone approves the run on GitHub"},
	} {
		m := sampleTUI()
		m.data.out.Evidence = nil
		m.data.out.Runs = []model.Run{{ID: 4, Number: 30, Attempt: 2, Workflow: "CI", Status: tc.status, Conclusion: tc.conclusion}}
		m.data.details[4] = model.RunData{Jobs: []model.Job{{ID: 1, Name: "Build", Status: "completed", Conclusion: "success"}}}
		v := plainScreen(m)
		if !strings.Contains(v, tc.want) || !strings.Contains(v, "attempt 2") {
			t.Fatalf("%s/%s: missing %q in\n%s", tc.status, tc.conclusion, tc.want, v)
		}
	}
}

func TestRunVerbs(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"completed", "failure"}: "failed", {"completed", "timed_out"}: "timed out", {"queued", ""}: "is queued",
		{"in_progress", ""}: "is running", {"completed", "startup_failure"}: "failed to start", {"completed", "weird\x1b[2J"}: "finished: weird",
	} {
		if got := runVerb(model.Run{Status: in[0], Conclusion: in[1]}); !strings.HasPrefix(got, want) || strings.Contains(got, "\x1b") {
			t.Errorf("%v: %q", in, got)
		}
	}
}
