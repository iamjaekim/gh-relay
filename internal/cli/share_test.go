package cli

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestShareSelectedSnapshotAndCaveats(t *testing.T) {
	m := sampleTUI()
	r := m.runs()[0]
	s := shareSummary(m.data.out, r)
	for _, v := range []string{"octo/app", "Commit:", "Mongo", "not a proven root cause", "Review log text"} {
		if !strings.Contains(s, v) {
			t.Fatal(v, s)
		}
	}
	m.data.out.Runs[1].Conclusion = "success"
	s = shareSummary(m.data.out, m.data.out.Runs[1])
	if strings.Contains(s, "Mongo") {
		t.Fatal("other run evidence leaked")
	}
}
func TestShareSanitizesAndBoundsFields(t *testing.T) {
	o := demoSnapshot().data.out
	o.Evidence[0].Evidence.Primary.Text = "\x1b]52;c;BAD\a" + strings.Repeat("가", 3000)
	s := shareSummary(o, o.Runs[0])
	if strings.Contains(s, "\x1b") || !utf8.ValidString(s) || len(s) > 6500 || !strings.Contains(s, "truncated") || !strings.Contains(s, "DEMO") {
		t.Fatal("unsafe/unbounded", len(s))
	}
}
func TestSharePreviewDoesNotCopyAndExplicitCopyIsFrozen(t *testing.T) {
	m := sampleTUI()
	calls := 0
	copied := ""
	m.deps.CopyText = func(s string) error { calls++; copied = s; return nil }
	key(m, 'y', "y")
	if m.sv == nil || calls != 0 {
		t.Fatal("preview wrote clipboard")
	}
	saved := m.sv.text
	m.data.out.Target.SHA = "changed"
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no copy command")
	}
	m.Update(cmd())
	if calls != 1 || copied != saved || !strings.Contains(m.sv.status, "Copied") {
		t.Fatal("not frozen/explicit")
	}
	key(m, tea.KeyEsc)
	if m.sv != nil {
		t.Fatal("no back")
	}
}
func TestShareClipboardFailureAndClosedViewReply(t *testing.T) {
	m := sampleTUI()
	m.deps.CopyText = func(string) error { return errors.New("unavailable") }
	m.openShare()
	v := m.sv
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(cmd())
	if m.sv.status != "unavailable" {
		t.Fatal(m.sv.status)
	}
	m.sv = nil
	m.Update(copySummaryMsg{v, nil})
	if m.sv != nil {
		t.Fatal("closed view reopened")
	}
}
func TestClipboardHelpersAreExplicitAndNoShell(t *testing.T) {
	for _, platform := range []string{"darwin", "windows", "linux"} {
		called := ""
		args := []string{}
		e := copyClipboardWith("$(bad)", platform, func(k string) string {
			if k == "DISPLAY" {
				return ":0"
			}
			return ""
		}, func(s string) (string, error) { return "/usr/bin/" + s, nil }, func(s string, a []string) error { called = s; args = a; return nil })
		if e != nil || called == "" || strings.Contains(strings.Join(args, " "), "bad") {
			t.Fatal(platform, called, args, e)
		}
	}
}
func TestClipboardSSHAndMissingHelperFallback(t *testing.T) {
	for _, ssh := range []bool{true, false} {
		looked := false
		e := copyClipboardWith("s", "darwin", func(k string) string {
			if ssh && k == "SSH_CONNECTION" {
				return "present"
			}
			return ""
		}, func(string) (string, error) { looked = true; return "", errors.New("missing") }, func(string, []string) error { t.Fatal("ran clipboard"); return nil })
		if e == nil || !strings.Contains(e.Error(), "--share") || (ssh && looked) {
			t.Fatal(e, looked)
		}
	}
}
func TestShareCLIAndConflicts(t *testing.T) {
	d := offlineDeps(t)
	code, out, err := exec(t, d, "--demo", "--share")
	if code != 0 || !strings.Contains(out, "DEMO") || !strings.Contains(out, "Mongo") {
		t.Fatal(code, out, err)
	}
	for _, args := range [][]string{{"--demo", "--share", "--json"}, {"--demo", "--share", "--brief"}, {"logs", "4", "--share"}} {
		code, _, _ := exec(t, d, args...)
		if code != ExitUsage {
			t.Fatal(args, code)
		}
	}
	code, out, _ = exec(t, d, "--demo", "--share", "--max-bytes", "240")
	if code != 0 || len(out) > 240 {
		t.Fatal(code, len(out))
	}
}
func TestShareURLDoesNotAllowOtherHostOrCredentials(t *testing.T) {
	o := Output{}
	o.Target = model.Target{Host: "github.com", Owner: "o", Repo: "r"}
	for _, u := range []string{"https://evil.test/r", "javascript:alert(1)", "https://secret@github.com/r"} {
		s := shareSummary(o, model.Run{ID: 1, URL: u})
		if strings.Contains(s, "GitHub:") {
			t.Fatal(u)
		}
	}
}
func TestShareLayouts(t *testing.T) {
	for _, dim := range [][2]int{{80, 24}, {120, 40}, {35, 12}} {
		m := sampleTUI()
		m.width, m.height = dim[0], dim[1]
		m.openShare()
		v := plainScreen(m)
		if len(strings.Split(v, "\n")) > dim[1] {
			t.Fatal(dim, v)
		}
	}
}
