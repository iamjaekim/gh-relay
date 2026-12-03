package attribution

import (
	"strings"
	"testing"
	"time"

	"github.com/iamjaekim/gh-relay/internal/model"
)

const attemptJobs = "repos/o/r/actions/runs/30/attempts/1/jobs?per_page=100&page=1"
const siblingList = "repos/o/r/actions/workflows/7/runs?head_sha=head&status=completed&per_page=20"

func flakyRun(event string, attempt int) model.Run {
	return model.Run{ID: 30, Number: 30, Attempt: attempt, WorkflowID: 7, PRBaseSHA: "good", PRBaseRef: "main", PRBaseRepo: "o/r", HeadSHA: "head", Event: event, CreatedAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}
}
func lookRun(a *apiFake, run model.Run) RunResult {
	return Lookup(a, model.Target{Owner: "o", Repo: "r"}, run, []model.Job{{Name: "Backend (linux)", Status: "completed", Conclusion: "failure"}}, model.Evidence{}, nil)
}
func flakyCalls(a *apiFake) int {
	n := 0
	for _, c := range a.calls {
		if strings.Contains(c, "runs/30/attempts/") || strings.Contains(c, "head_sha=") || strings.Contains(c, "runs/31/") {
			n++
		}
	}
	return n
}

func TestFlakyFromEarlierPassingAttempt(t *testing.T) {
	a := setup("good")
	a.bodies[attemptJobs] = `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"success"}]}`
	r := lookRun(a, flakyRun("pull_request", 2))
	d := r.Jobs[0].Decision
	if d.Class != Flaky || d.Strength != "high" || d.Flaky == nil || d.Flaky.Source != "attempt" || d.Flaky.Attempt != 1 || !strings.Contains(d.Reasons[0], "attempt 1") {
		t.Fatalf("%+v", r)
	}
	// The base comparison still runs and stays attached as context.
	if d.Baseline == nil || d.Baseline.RunNumber != 24 || len(d.Reasons) < 2 || r.Summary.Class != Flaky {
		t.Fatalf("%+v", r)
	}
	if flakyCalls(a) > flakyBudget {
		t.Fatalf("flaky calls %v", a.calls)
	}
}

func TestSingleFailureIsNeverFlaky(t *testing.T) {
	a := setup("good")
	r := lookRun(a, flakyRun("pull_request", 1))
	if r.Jobs[0].Decision.Class == Flaky || r.Jobs[0].Decision.Flaky != nil || flakyCalls(a) != 0 {
		t.Fatalf("%+v calls=%v", r, a.calls)
	}
}

func TestFailedEarlierAttemptIsNotFlaky(t *testing.T) {
	a := setup("good")
	a.bodies[attemptJobs] = `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"failure"}]}`
	if r := lookRun(a, flakyRun("pull_request", 2)); r.Jobs[0].Decision.Class != New {
		t.Fatalf("%+v", r)
	}
}

func TestAmbiguousOrTruncatedAttemptIsNotFlaky(t *testing.T) {
	for _, body := range []string{
		`{"total_count":2,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"success"},{"name":"Backend (linux)","status":"completed","conclusion":"failure"}]}`,
		`{"total_count":150,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"success"}]}`,
		`{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"skipped"}]}`,
	} {
		a := setup("good")
		a.bodies[attemptJobs] = body
		if r := lookRun(a, flakyRun("pull_request", 2)); r.Jobs[0].Decision.Class == Flaky {
			t.Fatalf("%s => %+v", body, r)
		}
	}
}

func TestFlakyFromSameCommitPushRun(t *testing.T) {
	a := setup("good")
	a.bodies[siblingList] = `{"workflow_runs":[{"id":30,"run_number":30,"run_attempt":1,"head_sha":"head","event":"push","status":"completed","conclusion":"failure"},{"id":31,"run_number":29,"run_attempt":1,"head_sha":"head","event":"push","status":"completed","conclusion":"success"}]}`
	a.bodies["repos/o/r/actions/runs/31/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"success"}]}`
	r := lookRun(a, flakyRun("push", 1))
	d := r.Jobs[0].Decision
	if d.Class != Flaky || d.Strength != "high" || d.Flaky == nil || d.Flaky.Source != "run" || d.Flaky.RunNumber != 29 || flakyCalls(a) != 2 {
		t.Fatalf("%+v calls=%v", r, a.calls)
	}
}

func TestDispatchSiblingIsWeaker(t *testing.T) {
	a := setup("good")
	a.bodies[siblingList] = `{"workflow_runs":[{"id":31,"run_number":29,"run_attempt":1,"head_sha":"head","event":"push","status":"completed","conclusion":"success"}]}`
	a.bodies["repos/o/r/actions/runs/31/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"name":"Backend (linux)","status":"completed","conclusion":"success"}]}`
	r := lookRun(a, flakyRun("workflow_dispatch", 1))
	if d := r.Jobs[0].Decision; d.Class != Flaky || d.Strength != "medium" || !strings.Contains(d.Reasons[0], "dispatch") {
		t.Fatalf("%+v", r)
	}
}

func TestPullRequestRunsAreNotComparedAcrossRuns(t *testing.T) {
	a := setup("good")
	a.bodies[siblingList] = `{"workflow_runs":[{"id":31,"run_number":29,"run_attempt":1,"head_sha":"head","event":"pull_request","status":"completed","conclusion":"success"}]}`
	r := lookRun(a, flakyRun("pull_request", 1))
	if r.Jobs[0].Decision.Class == Flaky || flakyCalls(a) != 0 {
		t.Fatalf("%+v calls=%v", r, a.calls)
	}
	// A push run never borrows a PR run's pass either.
	a = setup("good")
	a.bodies[siblingList] = `{"workflow_runs":[{"id":31,"run_number":29,"run_attempt":1,"head_sha":"head","event":"pull_request","status":"completed","conclusion":"success"}]}`
	if r = lookRun(a, flakyRun("push", 1)); r.Jobs[0].Decision.Class == Flaky {
		t.Fatalf("%+v", r)
	}
}

func TestFlakyHistoryErrorsAreLimitsNotVerdicts(t *testing.T) {
	a := setup("good")
	r := lookRun(a, flakyRun("push", 2))
	if r.Jobs[0].Decision.Class == Flaky || !strings.Contains(strings.Join(r.Limits, " "), "flaky check incomplete") || flakyCalls(a) > flakyBudget {
		t.Fatalf("%+v calls=%v", r, a.calls)
	}
}
