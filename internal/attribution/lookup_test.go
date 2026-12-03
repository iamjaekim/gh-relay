package attribution

import (
	"encoding/json"
	"fmt"
	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"testing"
	"time"
)

type apiFake struct {
	bodies map[string]string
	calls  []string
}

func (a *apiFake) Get(p string, v interface{}) error {
	a.calls = append(a.calls, p)
	if s, ok := a.bodies[p]; ok {
		return json.Unmarshal([]byte(s), v)
	}
	return fmt.Errorf("missing %s", p)
}
func setup(baseSHA string) *apiFake {
	return &apiFake{bodies: map[string]string{
		"repos/o/r/commits/head/pulls?per_page=100":                                              `[{"state":"open","head":{"sha":"head"},"base":{"ref":"main","sha":"` + baseSHA + `","repo":{"full_name":"o/r"}}}]`,
		"repos/o/r/actions/workflows/7/runs?branch=main&event=push&status=completed&per_page=20": `{"workflow_runs":[{"id":26,"run_number":26,"run_attempt":1,"head_sha":"skip","event":"push","status":"completed","created_at":"2026-11-21T00:16:42Z"},{"id":24,"run_number":24,"run_attempt":1,"head_sha":"good","event":"push","status":"completed","created_at":"2026-11-21T00:11:17Z"}]}`,
		"repos/o/r/actions/runs/26/attempts/1/jobs?per_page=100&page=1":                          `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"skipped"}]}`,
		"repos/o/r/actions/runs/24/attempts/1/jobs?per_page=100&page=1":                          `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"success"}]}`,
		"repos/o/r/compare/good...head":                                                          `{"status":"ahead","ahead_by":1,"behind_by":0,"total_commits":1,"merge_base_commit":{"sha":"good"},"commits":[{"sha":"head","commit":{"message":"Change"}}]}`,
	}}
}
func look(a *apiFake) RunResult {
	return Lookup(a, model.Target{Owner: "o", Repo: "r"}, model.Run{ID: 30, WorkflowID: 7, PRBaseSHA: "good", PRBaseRef: "main", PRBaseRepo: "o/r", HeadSHA: "head", Event: "pull_request", CreatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}, []model.Job{{Name: "Backend (linux)", Status: "completed", Conclusion: "failure"}}, model.Evidence{}, nil)
}
func TestLookupSkipsUnexecutedAndLimitsRequests(t *testing.T) {
	a := setup("newer-base")
	r := look(a)
	if len(r.Jobs) != 1 || r.Jobs[0].Decision.Class != Unknown || r.Jobs[0].Decision.Baseline == nil || r.Jobs[0].Decision.Baseline.RunNumber != 24 || len(a.calls) > 6 {
		t.Fatalf("result=%+v calls=%v", r, a.calls)
	}
}
func TestLookupVerifiedBasePass(t *testing.T) {
	a := setup("good")
	r := look(a)
	if r.Jobs[0].Decision.Class != New || r.Jobs[0].Decision.Strength != "medium" || len(a.calls) > 6 {
		t.Fatalf("result=%+v calls=%v", r, a.calls)
	}
}
func TestLookupBaseFailureAndAmbiguity(t *testing.T) {
	a := setup("good")
	a.bodies["repos/o/r/actions/runs/24/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"failure"}]}`
	r := look(a)
	if r.Jobs[0].Decision.Class != AlsoOnBase || r.Jobs[0].Decision.Strength != "medium" {
		t.Fatal(r)
	}
	a = setup("good")
	a.bodies["repos/o/r/actions/runs/24/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":2,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"success"},{"name":"Backend (linux)","status":"completed","conclusion":"failure"}]}`
	r = look(a)
	if r.Jobs[0].Decision.Class != Unknown || !strings.Contains(strings.Join(r.Limits, " "), "ambiguous") {
		t.Fatal(r)
	}
}
func TestLookupMissingPRStaysUnknown(t *testing.T) {
	a := setup("good")
	a.bodies["repos/o/r/commits/head/pulls?per_page=100"] = `[]`
	a.bodies["repos/o/r"] = `{"default_branch":"main"}`
	r := look(a)
	if r.Jobs[0].Decision.Class != Unknown || r.Jobs[0].Decision.Baseline == nil || len(a.calls) > 6 {
		t.Fatalf("%+v %v", r, a.calls)
	}
}
func TestLookupRejectsForkIdentityAndBudget(t *testing.T) {
	a := setup("good")
	a.bodies["repos/o/r/commits/head/pulls?per_page=100"] = `[{"state":"open","head":{"sha":"head"},"base":{"ref":"main","sha":"good","repo":{"full_name":"upstream/r"}}}]`
	r := look(a)
	if r.Jobs[0].Decision.Class != Unknown || !strings.Contains(strings.Join(r.Limits, " "), "Fork") {
		t.Fatal(r)
	}
	a = setup("newer")
	delete(a.bodies, "repos/o/r/actions/runs/24/attempts/1/jobs?per_page=100&page=1")
	r = look(a)
	if r.Jobs[0].Decision.Class != Unknown || len(a.calls) > 6 {
		t.Fatal(r)
	}
}

type rawFake struct {
	calls int
	text  string
}

func (f *rawFake) Download(path string) ([]byte, error) { f.calls++; return []byte(f.text), nil }
func TestCompareSameSignatureWithinBudget(t *testing.T) {
	a := setup("good")
	a.bodies["repos/o/r/actions/runs/24/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"id":100,"name":"Backend (linux)","status":"completed","conclusion":"failure","steps":[{"number":1,"name":"Test","status":"completed","conclusion":"failure"}]}]}`
	job := model.Job{ID: 101, Name: "Backend (linux)", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 1, Name: "Test", Status: "completed", Conclusion: "failure"}}}
	log := model.Log{Source: "step", JobID: 101, Step: 1, Lines: []string{"Error: database connection refused"}, Complete: true}
	ev := evidence.Analyze(model.RunData{Jobs: []model.Job{job}, Logs: []model.Log{log}})
	if ev.Primary == nil || ev.Primary.Signature == "" {
		t.Fatalf("missing primary %+v", ev)
	}
	raw := &rawFake{text: "Error: database connection refused"}
	result := Lookup(a, model.Target{Owner: "o", Repo: "r"}, model.Run{ID: 30, WorkflowID: 7, PRBaseSHA: "good", PRBaseRef: "main", PRBaseRepo: "o/r", HeadSHA: "head", Event: "pull_request", CreatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}, []model.Job{job}, ev, raw)
	if result.Jobs[0].Decision.Class != AlsoOnBase || result.Jobs[0].Decision.Strength != "high" || len(a.calls)+raw.calls > 6 {
		t.Fatalf("%+v calls %d+%d", result, len(a.calls), raw.calls)
	}
}
func TestCleanUnsafeTerminalBytes(t *testing.T) {
	v := clean("hello\x1b[31mred\x1b[0m\x1b]0;evil\x07\u202eevil")
	if strings.ContainsAny(v, "\x1b\a\u202e") {
		t.Fatalf("unsafe: %q", v)
	}
}
func TestRunSpecificPRBaseMustMatch(t *testing.T) {
	a := setup("good")
	job := model.Job{Name: "Backend (linux)", Status: "completed", Conclusion: "failure"}
	run := model.Run{ID: 30, WorkflowID: 7, HeadSHA: "head", Event: "pull_request", PRBaseSHA: "different", PRBaseRef: "main", PRBaseRepo: "o/r", CreatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}
	result := Lookup(a, model.Target{Owner: "o", Repo: "r"}, run, []model.Job{job}, model.Evidence{}, nil)
	if result.Jobs[0].Decision.Class != Unknown || !strings.Contains(strings.Join(result.Limits, " "), "no longer matches") {
		t.Fatalf("%+v", result)
	}
}
func TestDefaultBranchObservedRedStreak(t *testing.T) {
	a := setup("good")
	a.bodies["repos/o/r/commits/head/pulls?per_page=100"] = `[]`
	a.bodies["repos/o/r"] = `{"default_branch":"main"}`
	a.bodies["repos/o/r/actions/runs/26/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"failure"}]}`
	run := model.Run{ID: 30, Number: 30, WorkflowID: 7, HeadSHA: "head", HeadBranch: "main", Event: "push", CreatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}
	result := Lookup(a, model.Target{Owner: "o", Repo: "r"}, run, []model.Job{{Name: "Backend (linux)", Status: "completed", Conclusion: "failure"}}, model.Evidence{}, nil)
	st := result.Jobs[0].Decision.Streak
	if st == nil || st.ObservedFailedRuns != 2 || st.OldestRunNumber != 26 || !st.BoundaryObserved || result.Jobs[0].Decision.Class != Unknown {
		t.Fatalf("%+v calls=%v", result, a.calls)
	}
}

func TestRollupMixedAndUniform(t *testing.T) {
	a := JobResult{Decision: Decision{Class: New, Strength: "high"}}
	b := JobResult{Decision: Decision{Class: New, Strength: "medium"}}
	if x := rollup([]JobResult{a, b}); x.Class != New || x.Strength != "medium" {
		t.Fatal(x)
	}
	b.Decision.Class = AlsoOnBase
	if x := rollup([]JobResult{a, b}); x.Class != Unknown {
		t.Fatal(x)
	}
	if x := rollup(nil); x.Class != Unknown {
		t.Fatal(x)
	}
}

func TestContextFieldsAndBaseOnlyCount(t *testing.T) {
	a := setup("newer-base")
	a.bodies["repos/o/r/compare/good...head"] = `{"status":"ahead","ahead_by":4,"total_commits":4,"merge_base_commit":{"sha":"good"},"commits":[{"sha":"skip"},{"sha":"newer-base"},{"sha":"pr1"},{"sha":"head"}],"files":[{"filename":"backend/src/app.go"},{"filename":"src/app.go"}]}`
	a.bodies["repos/o/r/compare/good...newer-base"] = `{"status":"ahead","ahead_by":2,"total_commits":2,"merge_base_commit":{"sha":"good"},"commits":[{"sha":"skip"},{"sha":"newer-base"}]}`
	job := model.Job{Name: "Backend (linux)", Status: "completed", Conclusion: "failure"}
	run := model.Run{ID: 30, WorkflowID: 7, PRBaseSHA: "newer-base", PRBaseRef: "main", PRBaseRepo: "o/r", HeadSHA: "head", Event: "pull_request", CreatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}
	ev := model.Evidence{Coverage: "full", Primary: &model.Candidate{Job: job.Name, Text: "backend/src/app.go:42: failure"}}
	out := Lookup(a, model.Target{Owner: "o", Repo: "r"}, run, []model.Job{job}, ev, nil)
	d := out.Jobs[0].Decision
	if d.Class != Unknown || d.BaseUntestedCommits == nil || *d.BaseUntestedCommits != 2 || d.BaseUntestedReason != "" || d.Range == nil || len(d.Range.FilesInEvidence) != 1 || d.Range.FilesInEvidence[0] != "backend/src/app.go" || !d.Range.FilesInEvidenceComplete || len(a.calls) > 6 {
		t.Fatalf("%+v calls=%v", out, a.calls)
	}
}
func TestMissingBaseOrExhaustedBudgetReturnsNullCount(t *testing.T) {
	a := setup("newer-base")
	out := look(a)
	d := out.Jobs[0].Decision
	if d.Class != Unknown || d.BaseUntestedCommits != nil || d.BaseUntestedReason == "" {
		t.Fatalf("%+v", out)
	}
}
func TestPartialFileListFlagsEvidenceMatchIncomplete(t *testing.T) {
	a := setup("good")
	a.bodies["repos/o/r/compare/good...head"] = `{"status":"ahead","ahead_by":1,"total_commits":1,"merge_base_commit":{"sha":"good"},"commits":[{"sha":"head"}]}`
	job := model.Job{Name: "Backend (linux)", Status: "completed", Conclusion: "failure"}
	run := model.Run{ID: 30, WorkflowID: 7, PRBaseSHA: "good", PRBaseRef: "main", PRBaseRepo: "o/r", HeadSHA: "head", Event: "pull_request", CreatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}
	out := Lookup(a, model.Target{Owner: "o", Repo: "r"}, run, []model.Job{job}, model.Evidence{Coverage: "partial"}, nil)
	d := out.Jobs[0].Decision
	if d.Range == nil || d.Range.FilesInEvidenceComplete || d.BaseUntestedCommits == nil || *d.BaseUntestedCommits != 0 {
		t.Fatalf("%+v", out)
	}
}
