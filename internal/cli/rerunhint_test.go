package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func TestRunActionHint(t *testing.T) {
	failedJob := model.RunData{Jobs: []model.Job{{Status: "completed", Conclusion: "failure"}}}
	for _, tc := range []struct {
		name string
		run  model.Run
		data model.RunData
		want string
	}{
		{"failed job", model.Run{ID: 9, Status: "completed", Conclusion: "failure"}, failedJob, "gh run rerun 9 --failed"},
		{"timed out job", model.Run{ID: 9, Status: "completed", Conclusion: "timed_out"}, model.RunData{Jobs: []model.Job{{Status: "completed", Conclusion: "timed_out"}}}, "gh run rerun 9 --failed"},
		{"no jobs", model.Run{ID: 9, Status: "completed", Conclusion: "failure"}, model.RunData{}, ""},
		{"only successful jobs", model.Run{ID: 9, Status: "completed", Conclusion: "failure"}, model.RunData{Jobs: []model.Job{{Status: "completed", Conclusion: "success"}}}, ""},
		{"startup failure", model.Run{ID: 9, Status: "completed", Conclusion: "startup_failure"}, failedJob, ""},
		{"running", model.Run{ID: 9, Status: "in_progress"}, failedJob, ""},
		{"approval", model.Run{ID: 9, Status: "completed", Conclusion: "action_required"}, model.RunData{}, "Needs approval on GitHub"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runActionHint(tc.run, tc.data)
			if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	m := sampleTUI()
	m.data.out.Runs[0].Conclusion = "action_required"
	m.data.out.Verdict = model.VerdictNeedsApproval
	m.data.details[4] = model.RunData{}
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "gh run rerun") || !strings.Contains(v, "open GitHub to approve it") {
		t.Fatal(v)
	}
}

func TestShiftEnterHintFollowsTerminalSupport(t *testing.T) {
	m := sampleTUI()
	m.lv = &logViewState{runID: 4, matches: []int{1}}
	if v := ansi.Strip(m.View().Content); strings.Contains(v, "shift+enter") || !strings.Contains(v, "N prev") {
		t.Fatal(v)
	}
	m.Update(tea.KeyboardEnhancementsMsg{Flags: ansi.KittyDisambiguateEscapeCodes})
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "shift+enter/N prev") {
		t.Fatal(v)
	}
}

type quitView struct{}

func (quitView) Init() tea.Cmd                       { return tea.Quit }
func (quitView) Update(tea.Msg) (tea.Model, tea.Cmd) { return quitView{}, nil }
func (quitView) View() tea.View                      { return newAltView("relay") }

func TestInteractiveViewRequestsKeyDisambiguation(t *testing.T) {
	var out bytes.Buffer
	p := tea.NewProgram(quitView{}, tea.WithInput(strings.NewReader("")), tea.WithOutput(&out), tea.WithWindowSize(80, 24))
	done := make(chan error, 1)
	go func() { _, err := p.Run(); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		p.Kill()
		t.Fatal("program did not quit")
	}
	for _, seq := range []string{ansi.PushKittyKeyboard(ansi.KittyDisambiguateEscapeCodes), ansi.SetModifyOtherKeys2} {
		if !strings.Contains(out.String(), seq) {
			t.Fatalf("missing %q in %q", seq, out.String())
		}
	}
}
