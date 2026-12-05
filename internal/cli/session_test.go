package cli

import (
	"fmt"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"sync"
	"testing"
	"time"
)

type perfRaw struct {
	mu      sync.Mutex
	calls   int
	missing bool
	delay   time.Duration
}

func (r *perfRaw) Download(p string) ([]byte, error) {
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	time.Sleep(r.delay)
	if r.missing {
		return nil, fmt.Errorf("unavailable")
	}
	return []byte("main_test.go:2: expected 1 got 2\n"), nil
}
func perfDeps() (Deps, *perfRaw) {
	d := fakeDeps("t")
	a := api()
	a["repos/octo/app/actions/runs?head_sha=abc1234567&per_page=100"] = `{"workflow_runs":[{"id":1,"name":"CI1","event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567","run_attempt":1},{"id":2,"name":"CI2","event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567","run_attempt":1},{"id":3,"name":"CI3","event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567","run_attempt":1}]}`
	for id := 1; id <= 3; id++ {
		for attempt := 1; attempt <= 2; attempt++ {
			a[fmt.Sprintf("repos/octo/app/actions/runs/%d/attempts/%d/jobs?per_page=100&page=1", id, attempt)] = fmt.Sprintf(`{"total_count":1,"jobs":[{"id":%d,"run_id":%d,"run_attempt":%d,"name":"Test","status":"completed","conclusion":"failure","steps":[{"number":1,"status":"completed","conclusion":"failure"}]}]}`, id*10, id, attempt)
		}
	}
	d.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	r := &perfRaw{}
	d.NewRaw = func(string) (fetch.Downloader, error) { return r, nil }
	return d, r
}
func TestSessionFirstSnapshotOnlyFetchesSelectedRun(t *testing.T) {
	d, r := perfDeps()
	s := newTUISession(options{}, d)
	x := s.load(2)
	if x.err != nil {
		t.Fatal(x.err)
	}
	if len(x.data.details) != 1 || len(x.data.out.Evidence) != 1 || x.data.out.Evidence[0].RunID != 2 || r.calls != 1 {
		t.Fatal(x.data.out.Evidence, len(x.data.details), r.calls)
	}
	if len(x.data.details[2].Logs) != 1 {
		t.Fatal("analysis logs discarded")
	}
	s.load(2)
	if r.calls != 1 {
		t.Fatal("refresh refetched completed logs", r.calls)
	}
	s.load(3)
	if r.calls != 2 {
		t.Fatal("selection did not fetch exactly one new run", r.calls)
	}
}
func TestSessionAttemptsErrorsAndRunningAreNotStale(t *testing.T) {
	d, raw := perfDeps()
	s := newTUISession(options{}, d)
	target := model.Target{Host: "github.com", Owner: "octo", Repo: "app"}
	run := model.Run{ID: 1, Attempt: 1, Status: "completed", Conclusion: "failure"}
	if _, err := s.collect(target, run); err != nil {
		t.Fatal(err)
	}
	s.collect(target, run)
	if raw.calls != 1 {
		t.Fatal(raw.calls)
	}
	run.Attempt = 2
	s.collect(target, run)
	if raw.calls != 2 {
		t.Fatal("attempt reuse", raw.calls)
	}
	run.Status = "in_progress"
	s.collect(target, run)
	s.collect(target, run)
	if raw.calls != 4 {
		t.Fatal("running data cached", raw.calls)
	}
	bad := newTUISession(options{}, d)
	raw.missing = true
	run.Status = "completed"
	bad.collect(target, run)
	n := raw.calls
	bad.collect(target, run)
	if raw.calls == n {
		t.Fatal("unavailable log cached")
	}
}
func TestProgressiveDetailIsAppliedAndStaleMessagesDiscarded(t *testing.T) {
	d, r := perfDeps()
	m := newTUIModel(options{}, d)
	x := m.load(0)
	m.Update(x)
	if len(m.data.details) != 1 {
		t.Fatal(len(m.data.details))
	}
	// Snapshot handling schedules the first background collection.
	if !m.detailBusy {
		t.Fatal("background detail was not scheduled")
	}
	m.detailBusy = false
	cmd := m.nextDetail()
	if cmd == nil {
		t.Fatal("no progressive collection")
	}
	v := cmd().(detailMsg)
	m.applyDetail(v)
	if len(m.data.details) != 2 || r.calls != 2 {
		t.Fatal(len(m.data.details), r.calls)
	}
	m.revision++
	v.run.ID = 3
	m.applyDetail(v)
	if _, ok := m.data.details[3]; ok {
		t.Fatal("stale detail overwrote newer snapshot")
	}
	// Logs fetched for evidence are already available to Enter, without another request.
	m.seedLogs()
	if cmd := m.openLogView(false); cmd != nil {
		t.Fatal("opening retained logs should be instant")
	}
	if m.lv == nil || len(m.logs[m.lv.runID].rows) == 0 {
		t.Fatal("logs not retained")
	}
}
func TestSessionCacheBounds(t *testing.T) {
	d, _ := perfDeps()
	s := newTUISession(options{}, d)
	// Oversized entries must never be cached.
	a := api()
	a["repos/octo/app/actions/runs/1/attempts/1/jobs?per_page=100&page=1"] = `{"total_count":1,"jobs":[{"id":10,"name":"Test","status":"completed","conclusion":"failure","steps":[{"number":1,"status":"completed","conclusion":"failure"}]}]}`
	d.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	d.NewRaw = func(string) (fetch.Downloader, error) {
		return fakeRaw{"repos/octo/app/actions/jobs/10/steps/1/logs": []byte(strings.Repeat("x", sessionCacheBytes+1))}, nil
	}
	s = newTUISession(options{}, d)
	_, e := s.collect(model.Target{Owner: "octo", Repo: "app"}, model.Run{ID: 1, Attempt: 1, Status: "completed"})
	if e != nil {
		t.Fatal(e)
	}
	if s.bytes > sessionCacheBytes || len(s.cache) != 0 {
		t.Fatal("unbounded cache")
	}
}

func TestCappedJobOpensItsGapNotAnotherJobEvidence(t *testing.T) {
	m := twoJobTUI()
	d := m.data.details[4]
	d.Logs = []model.Log{{JobID: 11, Step: 2, Source: "step", Lines: []string{"first job failure"}}}
	d.Gaps = []model.LogGap{{JobID: 12, Step: 3, Reason: "log fetch safety cap; open this run on GitHub for remaining logs"}}
	m.data.details[4] = d
	m.seedLogs()
	m.focus = 1
	m.openFocused()
	set := m.logs[4]
	if m.lv == nil || !strings.Contains(set.rows[m.lv.offset].text, "Frontend") || !strings.Contains(set.rows[m.lv.offset].text, "safety cap") {
		t.Fatal("missing job silently opened another job's log")
	}
}
func TestStaleLogReplyDoesNotReplaceNewAttempt(t *testing.T) {
	m := twoJobTUI()
	m.data.out.Runs[0].Attempt = 2
	old := &logSet{attempt: 1, status: "completed"}
	m.Update(logsMsg{runID: 4, set: old})
	if m.logs[4] == old {
		t.Fatal("old attempt log accepted")
	}
}
func TestCompletedLogRowsReusedAfterRefresh(t *testing.T) {
	d, _ := perfDeps()
	m := newTUIModel(options{}, d)
	m.Update(m.load(0))
	old := m.logs[1]
	if old == nil {
		t.Fatal("no retained logs")
	}
	m.Update(m.load(0))
	if m.logs[1] != old {
		t.Fatal("unchanged completed log rows rebuilt")
	}
}

func TestCompletedCacheEvictsOldRuns(t *testing.T) {
	d, _ := perfDeps()
	apiClient, _ := d.NewClient("")
	a := apiClient.(fakeAPI)
	template := a["repos/octo/app/actions/runs/1/attempts/1/jobs?per_page=100&page=1"]
	for id := 4; id <= 10; id++ {
		a[fmt.Sprintf("repos/octo/app/actions/runs/%d/attempts/1/jobs?per_page=100&page=1", id)] = template
	}
	s := newTUISession(options{}, d)
	target := model.Target{Host: "github.com", Owner: "octo", Repo: "app"}
	for id := 1; id <= 10; id++ {
		if _, e := s.collect(target, model.Run{ID: int64(id), Attempt: 1, Status: "completed", Conclusion: "failure"}); e != nil {
			t.Fatal(e)
		}
	}
	if len(s.cache) != 8 || s.bytes > sessionCacheBytes {
		t.Fatal(len(s.cache), s.bytes)
	}
	if _, ok := s.cached(target, model.Run{ID: 1, Attempt: 1, Status: "completed", Conclusion: "failure"}); ok {
		t.Fatal("oldest run not evicted")
	}
}
