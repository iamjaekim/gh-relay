package cli

import (
	"encoding/json"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"testing"
)

func TestPRFlagConflictsBeforeNetwork(t *testing.T) {
	for _, a := range [][]string{{"--pr", "0"}, {"--pr", "-1"}, {"--pr", "2", "--run", "3"}, {"--pr", "2", "--branch", "main"}, {"--demo", "--pr", "2"}, {"logs", "2", "--pr", "3"}, {"explain", "2", "--pr", "3"}} {
		c, _, _ := exec(t, offlineDeps(t), a...)
		if c != ExitUsage {
			t.Fatal(a, c)
		}
	}
}
func TestPRFormatsShareBriefAndJSON(t *testing.T) {
	d := fakeDeps("token")
	sha := strings.Repeat("a", 40)
	d.NewClient = func(string) (ghapi.Getter, error) {
		return fakeAPI{
			"repos/octo/app/pulls/42": `{"number":42,"head":{"sha":"` + sha + `","ref":"feat","repo":{"full_name":"octo/app"}}}`,
			"repos/octo/app/actions/runs?head_sha=" + sha + "&per_page=100": `{"workflow_runs":[{"id":3,"event":"pull_request","head_sha":"` + sha + `","status":"completed","conclusion":"success"}]}`,
			"repos/octo/app/commits/" + sha + "/check-runs?per_page=100":    `{"check_runs":[]}`, "repos/octo/app/commits/" + sha + "/status": `{"statuses":[]}`}, nil
	}
	for _, format := range []string{"--share", "--brief", "--json"} {
		c, out, e := exec(t, d, "--pr", "42", format)
		if c != 0 {
			t.Fatal(format, c, e)
		}
		if format == "--json" {
			var o Output
			if e := json.Unmarshal([]byte(out), &o); e != nil || o.Target.PRNumber != 42 || o.Target.Local.Dirty {
				t.Fatal(out, e)
			}
		} else if !strings.Contains(out, "#42") {
			t.Fatal(format, out)
		}
	}
}
func TestPRNumberVisibleOnTUI(t *testing.T) {
	m := sampleTUI()
	m.data.out.Target.PRNumber = 42
	if !strings.Contains(plainScreen(m), "PR #42") {
		t.Fatal("PR context invisible")
	}
	m.data.out.Target.Source = "pull_request_head"
	m.data.out.Target.Local = model.LocalState{}
}
