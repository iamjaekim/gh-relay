package target

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/iamjaekim/gh-relay/internal/model"
)

type fakeAPI map[string]string

func (f fakeAPI) Get(path string, v interface{}) error {
	body, ok := f[path]
	if !ok {
		return errors.New("404 " + path)
	}
	return json.Unmarshal([]byte(body), v)
}

const repo = "repos/o/r"

func base() fakeAPI {
	return fakeAPI{
		repo + "/commits/head1/check-runs?per_page=100": `{"check_runs":[{"name":"CI","status":"completed","conclusion":"failure","app":{"slug":"github-actions"}},{"name":"codecov/patch","status":"completed","conclusion":"failure","html_url":"https://x","app":{"slug":"codecov"}}]}`,
		repo + "/commits/head1/status":                  `{"statuses":[{"context":"vercel","state":"pending","target_url":"https://v"}]}`,
	}
}

func local(dirty, unpushed bool) model.LocalState {
	return model.LocalState{InRepo: true, Branch: "feat", HeadSHA: "head1", Dirty: dirty, Unpushed: unpushed}
}

func TestLocalHeadFailedRunAndOtherChecks(t *testing.T) {
	f := base()
	f[repo+"/actions/runs?head_sha=head1&per_page=100"] = `{"workflow_runs":[
		{"id":2,"name":"Lint","event":"push","run_number":5,"run_attempt":1,"status":"completed","conclusion":"success","head_sha":"head1","created_at":"2026-11-26T10:00:00Z"},
		{"id":3,"name":"CI","event":"pull_request","run_number":9,"run_attempt":2,"status":"completed","conclusion":"failure","head_sha":"head1","created_at":"2026-11-26T11:00:00Z"}]}`
	res, err := Resolve(Input{Owner: "o", Repo: "r", Local: local(true, false), LocalMatches: true}, f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Target.Source != "local_head" || res.Target.SHA != "head1" || res.Verdict != model.VerdictFailed {
		t.Fatalf("%+v", res)
	}
	if res.Runs[0].ID != 3 || res.Runs[0].Attempt != 2 {
		t.Fatalf("latest run should be first: %+v", res.Runs)
	}
	if len(res.OtherChecks) != 2 || res.OtherChecks[0].Name != "codecov/patch" || res.OtherChecks[0].State != "failure" || res.OtherChecks[0].Required != nil {
		t.Fatalf("other checks: %+v", res.OtherChecks)
	}
	if !strings.Contains(strings.Join(res.Notes, "|"), "Uncommitted") {
		t.Fatalf("dirty note missing: %v", res.Notes)
	}
}

func TestNoRunForHeadUsesHistoryOnlyAsHistory(t *testing.T) {
	f := base()
	f[repo+"/actions/runs?head_sha=head1&per_page=100"] = `{"workflow_runs":[]}`
	f[repo+"/actions/runs?branch=feat&per_page=20"] = `{"workflow_runs":[{"id":0,"name":"Graph Update","event":"dynamic","status":"completed","conclusion":"success","head_sha":"new"},{"id":1,"name":"CI","status":"completed","conclusion":"failure","head_sha":"old"}]}`
	res, err := Resolve(Input{Owner: "o", Repo: "r", Local: local(false, true), LocalMatches: true}, f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != model.VerdictNoRun || len(res.Runs) != 0 {
		t.Fatalf("old failure must not become the verdict: %+v", res)
	}
	if res.History == nil || res.History.HeadSHA != "old" {
		t.Fatalf("history: %+v", res.History)
	}
	if !strings.Contains(strings.Join(res.Notes, "|"), "not pushed") {
		t.Fatalf("unpushed note missing: %v", res.Notes)
	}
}

func TestExplicitRunWins(t *testing.T) {
	f := base()
	f[repo+"/actions/runs/77"] = `{"id":77,"name":"CI","status":"in_progress","head_sha":"head1","head_branch":"x"}`
	res, err := Resolve(Input{Owner: "o", Repo: "r", RunID: 77, Local: local(false, false), LocalMatches: true}, f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Target.Source != "run_id" || len(res.Runs) != 1 || res.Verdict != model.VerdictRunning {
		t.Fatalf("%+v", res)
	}
}

func TestDefaultBranchOutsideClone(t *testing.T) {
	f := base()
	f[repo] = `{"default_branch":"main"}`
	f[repo+"/commits/main"] = `{"sha":"head1"}`
	f[repo+"/actions/runs?head_sha=head1&per_page=100"] = `{"workflow_runs":[{"id":5,"event":"push","status":"completed","conclusion":"success","head_sha":"head1"},{"id":6,"event":"schedule","name":"Triage","status":"completed","conclusion":"failure","head_sha":"head1"}]}`
	res, err := Resolve(Input{Owner: "o", Repo: "r"}, f)
	if err != nil {
		t.Fatal(err)
	}
	if res.Target.Source != "default_branch" || res.Verdict != model.VerdictPassed || res.Target.Local.InRepo || len(res.UnrelatedRuns) != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestRunsForOtherSHAsAreIgnored(t *testing.T) {
	f := base()
	f[repo+"/actions/runs?head_sha=head1&per_page=100"] = `{"workflow_runs":[{"id":9,"status":"completed","conclusion":"failure","head_sha":"other"}]}`
	f[repo+"/actions/runs?branch=feat&per_page=20"] = `{"workflow_runs":[]}`
	res, _ := Resolve(Input{Owner: "o", Repo: "r", Local: local(false, false), LocalMatches: true}, f)
	if res.Verdict != model.VerdictNoRun {
		t.Fatalf("%+v", res)
	}
}

func TestVerdict(t *testing.T) {
	r := func(s, c string) model.Run { return model.Run{Status: s, Conclusion: c} }
	cases := []struct {
		runs []model.Run
		want model.Verdict
	}{
		{nil, model.VerdictNoRun},
		{[]model.Run{r("completed", "success"), r("completed", "skipped")}, model.VerdictPassed},
		{[]model.Run{r("in_progress", ""), r("completed", "failure")}, model.VerdictFailed},
		{[]model.Run{r("queued", ""), r("completed", "success")}, model.VerdictRunning},
		{[]model.Run{r("completed", "action_required")}, model.VerdictNeedsApproval},
		{[]model.Run{r("completed", "cancelled")}, model.VerdictUnknown},
		{[]model.Run{r("completed", "timed_out")}, model.VerdictFailed},
	}
	for i, c := range cases {
		if got := Verdict(c.runs); got != c.want {
			t.Errorf("case %d: got %s want %s", i, got, c.want)
		}
	}
}

func TestSkipCINote(t *testing.T) {
	f := base()
	f[repo+"/actions/runs?head_sha=head1&per_page=100"] = `{"workflow_runs":[]}`
	f[repo+"/actions/runs?branch=feat&per_page=20"] = `{"workflow_runs":[]}`
	l := local(false, false)
	l.SkipCI = true
	res, _ := Resolve(Input{Owner: "o", Repo: "r", Local: l, LocalMatches: true}, f)
	if !strings.Contains(strings.Join(res.Notes, "|"), "skip ci") {
		t.Fatalf("%v", res.Notes)
	}
}

func TestNoRunWording(t *testing.T) {
	now := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, date, msg                     string
		branch, unpushed, skip, grace, hint bool
		want                                string
	}{
		{name: "fresh remote HEAD", date: "2026-11-27T07:59:01Z", grace: true, want: "No workflow run for head1 yet."},
		{name: "old branch", date: "2026-11-27T07:57:00Z", branch: true, hint: true, want: "No workflow ran for this commit."},
		{name: "unknown age", hint: true, want: "No workflow ran for this commit."},
		{name: "future timestamp", date: "2026-11-27T08:01:00Z", hint: true, want: "No workflow ran for this commit."},
		{name: "unpushed local", unpushed: true, hint: true, want: "HEAD head1 is not pushed"},
		{name: "skip local", skip: true, hint: true, want: "no run is expected"},
		{name: "skip explicit branch", date: "2026-11-27T07:59:01Z", msg: "test [skip ci]", branch: true, hint: true, want: "no run is expected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := base()
			f[repo+"/actions/runs?head_sha=head1&per_page=100"] = `{"workflow_runs":[]}`
			f[repo+"/actions/runs?branch=feat&per_page=20"] = `{"workflow_runs":[{"event":"dynamic","head_sha":"older"}]}`
			f[repo+"/actions/workflows?per_page=1"] = `{"total_count":2}`
			commit := `{"sha":"head1","commit":{"message":"` + tc.msg + `"}}`
			if tc.date != "" {
				commit = `{"sha":"head1","commit":{"message":"` + tc.msg + `","committer":{"date":"` + tc.date + `"}}}`
			}
			f[repo+"/commits/head1"], f[repo+"/commits/feat"] = commit, commit
			in := Input{Owner: "o", Repo: "r", Local: local(false, tc.unpushed), LocalMatches: true, now: func() time.Time { return now }}
			in.Local.SkipCI = tc.skip
			if tc.branch {
				in.Branch = "feat"
			}
			res, err := Resolve(in, f)
			notes := strings.Join(res.Notes, "\n")
			if err != nil || res.NoRunGrace != tc.grace || !strings.Contains(notes, tc.want) || strings.Contains(notes, "no push-triggered runs") != tc.hint {
				t.Fatalf("err=%v grace=%t notes=%q", err, res.NoRunGrace, notes)
			}
		})
	}
}

func TestMergedPRChecksAreContextOnly(t *testing.T) {
	for _, tc := range []struct {
		name, checks, statuses, message string
		skip, partial                   bool
		count                           int
	}{
		{name: "failed Actions and external status", checks: `{"check_runs":[{"name":"CI","status":"completed","conclusion":"failure","app":{"slug":"github-actions"}}]}`, statuses: `{"statuses":[{"context":"deploy","state":"success"}]}`, count: 2},
		{name: "skip marker", checks: `{"check_runs":[]}`, statuses: `{"statuses":[]}`, message: "[skip ci]", skip: true},
		{name: "unavailable checks", statuses: `{"statuses":[]}`, partial: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := base()
			f[repo+"/actions/runs?head_sha=head1&per_page=100"] = `{"workflow_runs":[]}`
			f[repo+"/commits/head1/pulls?per_page=30"] = `[
    {"number":13,"merge_commit_sha":"head1","head":{"sha":"open"}},
    {"number":14,"merged_at":"yes","merge_commit_sha":"other","head":{"sha":"unrelated"}},
    {"number":15,"merged_at":"yes","merge_commit_sha":"head1","head":{"sha":"head1"}},
    {"number":68,"merged_at":"yes","merge_commit_sha":"head1","head":{"sha":"prsha"}}]`
			f[repo+"/commits/prsha"] = `{"sha":"prsha","commit":{"message":"` + tc.message + `"}}`
			if tc.checks != "" {
				f[repo+"/commits/prsha/check-runs?per_page=100"] = tc.checks
			}
			f[repo+"/commits/prsha/status"] = tc.statuses
			res, err := Resolve(Input{Owner: "o", Repo: "r", Local: local(false, false), LocalMatches: true}, f)
			ctx := res.MergedPRChecks
			if err != nil || res.Verdict != model.VerdictNoRun || len(res.Runs) != 0 || len(res.OtherChecks) != 2 || ctx == nil || ctx.Number != 68 || ctx.HeadSHA != "prsha" || ctx.SkipCI != tc.skip || ctx.ChecksIncomplete != tc.partial || len(ctx.Checks) != tc.count {
				t.Fatalf("%+v, ctx=%+v, err=%v", res, ctx, err)
			}
			if tc.count == 2 && (ctx.Checks[0].App != "github-actions" || ctx.Checks[0].State != "failure") {
				t.Fatal(ctx.Checks)
			}
		})
	}
}

func TestRunCapturesBaseRepositoryIdentity(t *testing.T) {
	raw := `{"id":30,"workflow_id":7,"head_sha":"head","repository":{"id":42},"pull_requests":[{"head":{"sha":"head"},"base":{"sha":"base","ref":"main","repo":{"id":42,"name":"app","url":"https://api.github.com/repos/octo/app"}}}]}`
	var r apiRun
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatal(err)
	}
	got := r.model()
	if got.WorkflowID != 7 || got.PRBaseSHA != "base" || got.PRBaseRef != "main" || !got.PRBaseRepoSame {
		t.Fatalf("%+v", got)
	}
}
