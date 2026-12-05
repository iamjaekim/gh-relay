package target

import (
	"encoding/json"
	"fmt"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"testing"
)

const prHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const prBase = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func prFixture() fakeAPI {
	return fakeAPI{
		repo + "/pulls/42": fmt.Sprintf(`{"number":42,"head":{"sha":%q,"ref":"feature","repo":{"full_name":"fork/r"}},"base":{"sha":%q,"ref":"main","repo":{"full_name":"o/r"}},"merge_commit_sha":"cccccccccccccccccccccccccccccccccccccccc"}`, prHead, prBase),
		repo + "/actions/runs?head_sha=" + prHead + "&per_page=100": fmt.Sprintf(`{"workflow_runs":[{"id":4,"head_sha":%q,"event":"pull_request","status":"completed","conclusion":"failure","pull_requests":[{"number":42}]}]}`, prHead),
		repo + "/commits/" + prHead + "/check-runs?per_page=100":    `{"check_runs":[]}`, repo + "/commits/" + prHead + "/status": `{"statuses":[]}`}
}
func TestPRUsesExactHeadWithoutLocalState(t *testing.T) {
	f := prFixture()
	r, e := Resolve(Input{Host: "github.com", Owner: "o", Repo: "r", PRNumber: 42, LocalMatches: true, Local: local(true, true)}, f)
	if e != nil || r.Target.SHA != prHead || r.Target.Source != "pull_request_head" || r.Target.PRNumber != 42 || r.Target.Local.InRepo || len(r.Runs) != 1 || r.Verdict != model.VerdictFailed {
		t.Fatal(r, e)
	}
	if !strings.Contains(strings.Join(r.Notes, " "), "Fork PR") {
		t.Fatal(r.Notes)
	}
	if r.Runs[0].PRBaseSHA != prBase || !r.Runs[0].PRBaseRepoSame {
		t.Fatal(r.Runs)
	}
}
func TestPRRejectsOtherPRsTargetsAndSyntheticMerges(t *testing.T) {
	f := prFixture()
	f[repo+"/actions/runs?head_sha="+prHead+"&per_page=100"] = fmt.Sprintf(`{"workflow_runs":[{"id":1,"head_sha":%q,"event":"pull_request","status":"completed","conclusion":"success","pull_requests":[{"number":99}]},{"id":2,"head_sha":%q,"event":"pull_request_target","status":"completed","conclusion":"success"},{"id":3,"head_sha":%q,"event":"merge_group","status":"completed","conclusion":"success"},{"id":4,"head_sha":%q,"event":"pull_request","status":"completed","conclusion":"success"}]}`, prHead, prHead, prHead, prBase)
	r, e := Resolve(Input{Owner: "o", Repo: "r", PRNumber: 42}, f)
	if e != nil || len(r.Runs) != 0 || r.Verdict == model.VerdictPassed || r.History != nil || r.MergedPRChecks != nil {
		t.Fatal(r, e)
	}
	if !strings.Contains(strings.Join(r.Notes, " "), "does not substitute") {
		t.Fatal(r.Notes)
	}
}
func TestPRMissingHeadAPIErrorsAndDeletedFork(t *testing.T) {
	for _, body := range []string{`{"number":42,"head":{"sha":""}}`, `{"number":41,"head":{"sha":"` + prHead + `"}}`, `{"number":42,"head":{"sha":"bad&sha=other"}}`} {
		f := prFixture()
		f[repo+"/pulls/42"] = body
		if _, e := Resolve(Input{Owner: "o", Repo: "r", PRNumber: 42}, f); e == nil {
			t.Fatal(body)
		}
	}
	f := prFixture()
	delete(f, repo+"/pulls/42")
	if _, e := Resolve(Input{Owner: "o", Repo: "r", PRNumber: 42}, f); e == nil {
		t.Fatal("permission/404 ignored")
	}
	f = prFixture()
	f[repo+"/pulls/42"] = fmt.Sprintf(`{"number":42,"head":{"sha":%q,"repo":null}}`, prHead)
	r, e := Resolve(Input{Owner: "o", Repo: "r", PRNumber: 42}, f)
	if e != nil || len(r.Runs) != 1 || !strings.Contains(strings.Join(r.Notes, " "), "deleted or unavailable") {
		t.Fatal(r, e)
	}
}
func TestPRRunListingErrorDoesNotFallBack(t *testing.T) {
	f := prFixture()
	delete(f, repo+"/actions/runs?head_sha="+prHead+"&per_page=100")
	if _, e := Resolve(Input{Owner: "o", Repo: "r", PRNumber: 42}, f); e == nil {
		t.Fatal("run access error ignored")
	}
}
func TestPRRunSafetyCapDoesNotClaimPassed(t *testing.T) {
	f := prFixture()
	runs := []map[string]any{}
	for i := 0; i < 100; i++ {
		runs = append(runs, map[string]any{"id": i + 1, "head_sha": prHead, "event": "push", "status": "completed", "conclusion": "success"})
	}
	b, _ := json.Marshal(map[string]any{"workflow_runs": runs})
	f[repo+"/actions/runs?head_sha="+prHead+"&per_page=100"] = string(b)
	r, e := Resolve(Input{Owner: "o", Repo: "r", PRNumber: 42}, f)
	if e != nil || r.Verdict != model.VerdictUnknown {
		t.Fatal(r.Verdict, e)
	}
}
