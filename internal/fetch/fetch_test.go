package fetch

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

type fakeAPI map[string]string

func (f fakeAPI) Get(p string, v interface{}) error {
	b, ok := f[p]
	if !ok {
		return errors.New("404 " + p)
	}
	return json.Unmarshal([]byte(b), v)
}

type fakeRaw map[string][]byte

func (f fakeRaw) Download(p string) ([]byte, error) {
	if b, ok := f[p]; ok {
		return b, nil
	}
	return nil, &ghapi.Error{Kind: ghapi.KindNotFound, Status: 404, Path: p}
}

const jobsJSON = `{"total_count":3,"jobs":[
 {"id":10,"run_id":1,"run_attempt":1,"name":"Backend (lint, build, test)","status":"completed","conclusion":"failure","steps":[
   {"number":6,"name":"Lint","status":"completed","conclusion":"success"},
   {"number":8,"name":"Test","status":"completed","conclusion":"failure"}]},
 {"id":11,"run_id":1,"run_attempt":1,"name":"Mobile","status":"completed","conclusion":"success","steps":[]},
 {"id":12,"run_id":1,"run_attempt":1,"name":"Setup broke","status":"completed","conclusion":"failure","steps":[]}]}`

func fetcher(raw fakeRaw) *Fetcher {
	return &Fetcher{API: fakeAPI{"repos/o/r/actions/runs/1/attempts/1/jobs?per_page=100&page=1": jobsJSON}, Raw: raw, Owner: "o", Repo: "r"}
}

func TestCollectPrefersFailedStepLog(t *testing.T) {
	f := fetcher(fakeRaw{
		"repos/o/r/actions/jobs/10/steps/8/logs": []byte("\ufeff2026-11-23T17:53:51.1234567Z MongoServerSelectionError: x\r\n2026-11-23T17:53:52Z FAIL a.test.ts\n"),
		"repos/o/r/actions/jobs/12/logs":         []byte("runner died\n"),
	})
	d, err := f.Collect(model.Run{ID: 1, Attempt: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Jobs) != 3 || len(d.Logs) != 2 || len(d.Gaps) != 0 {
		t.Fatalf("jobs=%d logs=%+v gaps=%+v", len(d.Jobs), d.Logs, d.Gaps)
	}
	lg := d.Logs[0]
	if lg.Source != "step" || lg.Step != 8 || lg.Lines[0] != "MongoServerSelectionError: x" || lg.Lines[1] != "FAIL a.test.ts" {
		t.Fatalf("%+v", lg)
	}
	if d.Logs[1].Source != "job" || d.Logs[1].JobID != 12 {
		t.Fatalf("setup failure should use job log: %+v", d.Logs[1])
	}
}

func TestStepFallsBackToJobLog(t *testing.T) {
	f := fetcher(fakeRaw{"repos/o/r/actions/jobs/10/logs": []byte("whole job\n"), "repos/o/r/actions/jobs/12/logs": []byte("x\n")})
	d, _ := f.Collect(model.Run{ID: 1, Attempt: 1})
	if d.Logs[0].Source != "job" || !strings.Contains(d.Logs[0].Note, "step 8 log unavailable (not_found)") {
		t.Fatalf("%+v", d.Logs[0])
	}
}

func TestStepFallsBackToArchive(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("Backend (lint, build, test)/8_Test.txt")
	w.Write([]byte("from zip\n"))
	zw.Close()
	f := fetcher(fakeRaw{"repos/o/r/actions/runs/1/attempts/1/logs": buf.Bytes(), "repos/o/r/actions/jobs/12/logs": []byte("x\n")})
	d, _ := f.Collect(model.Run{ID: 1, Attempt: 1})
	if d.Logs[0].Source != "run_zip" || d.Logs[0].Complete || d.Logs[0].Lines[0] != "from zip" {
		t.Fatalf("%+v", d.Logs[0])
	}
}

func TestMissingLogsBecomeGaps(t *testing.T) {
	d, _ := fetcher(fakeRaw{}).Collect(model.Run{ID: 1, Attempt: 1})
	if len(d.Logs) != 0 || len(d.Gaps) != 2 || d.Gaps[0].Reason != "not_found" {
		t.Fatalf("%+v", d.Gaps)
	}
}

func TestRunningStepIsNotAvailableYet(t *testing.T) {
	f := fetcher(fakeRaw{})
	_, gap := f.StepLog(model.Job{ID: 5, Status: "in_progress"}, model.Step{Number: 3, Status: "in_progress"})
	if gap == nil || gap.Reason != "not_available_yet" {
		t.Fatalf("%+v", gap)
	}
}

func TestCompletedStepOfRunningJobIsFetched(t *testing.T) {
	f := fetcher(fakeRaw{"repos/o/r/actions/jobs/5/steps/2/logs": []byte("done step\n")})
	lg, gap := f.StepLog(model.Job{ID: 5, Status: "in_progress"}, model.Step{Number: 2, Status: "completed", Conclusion: "failure"})
	if gap != nil || lg.Lines[0] != "done step" {
		t.Fatalf("%+v %+v", lg, gap)
	}
}
