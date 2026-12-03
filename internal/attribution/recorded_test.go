package attribution

import (
	"encoding/json"
	"github.com/iamjaekim/gh-relay/internal/model"
	"os"
	"testing"
	"time"
)

func recorded(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/sample-ci30/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func TestRecordedSampleCI30(t *testing.T) {
	var source struct {
		ID         int64     `json:"id"`
		Number     int       `json:"run_number"`
		WorkflowID int64     `json:"workflow_id"`
		Head       string    `json:"head_sha"`
		Event      string    `json:"event"`
		Created    time.Time `json:"created_at"`
	}
	if err := json.Unmarshal([]byte(recorded(t, "run")), &source); err != nil {
		t.Fatal(err)
	}
	const root = "repos/acme/notes"
	a := &apiFake{bodies: map[string]string{
		root + "/commits/" + source.Head + "/pulls?per_page=100": recorded(t, "pulls"),
		root: `{"default_branch":"main"}`,
		root + "/actions/workflows/1001/runs?branch=main&event=push&status=completed&per_page=20": recorded(t, "history"),
		root + "/actions/runs/9100000026/attempts/1/jobs?per_page=100&page=1":                     recorded(t, "jobs-9100000026"),
		root + "/actions/runs/9100000024/attempts/1/jobs?per_page=100&page=1":                     recorded(t, "jobs-9100000024"),
		root + "/compare/71096ffa241f3d36f91a1e59e6f1bd9fcde4625f..." + source.Head:               recorded(t, "compare"),
	}}
	run := model.Run{ID: source.ID, Number: source.Number, WorkflowID: source.WorkflowID, HeadSHA: source.Head, Event: source.Event, CreatedAt: source.Created}
	out := Lookup(a, model.Target{Owner: "acme", Repo: "notes"}, run, []model.Job{{Name: "API (lint, build, test)", Status: "completed", Conclusion: "failure"}}, model.Evidence{}, nil)
	if len(out.Jobs) != 1 {
		t.Fatal(out)
	}
	d := out.Jobs[0].Decision
	if d.Class != Unknown || d.Baseline == nil || d.Baseline.RunNumber != 24 || d.Range == nil || d.Range.Ahead != 5 || len(a.calls) > 6 {
		t.Fatalf("%+v calls=%v", out, a.calls)
	}
}
