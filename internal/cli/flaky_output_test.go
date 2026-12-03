package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/iamjaekim/gh-relay/internal/attribution"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func TestBriefShowsFlakyPass(t *testing.T) {
	d := attribution.Decision{Class: attribution.Flaky, Strength: "high", Reasons: []string{"The same job passed on attempt 1 of this run and failed on attempt 2, on the same commit."}, Flaky: &attribution.FlakyEvidence{Source: "attempt", RunID: 9, RunNumber: 9, Attempt: 1, Event: "push", Conclusion: "success"}}
	out := Output{SchemaVersion: SchemaVersion, Resolution: model.Resolution{Target: model.Target{Owner: "o", Repo: "r", SHA: "head"}, Verdict: model.VerdictFailed, Runs: []model.Run{{ID: 9, Number: 59, Workflow: "Build"}, {ID: 10, Number: 60, Workflow: "Build"}}}, Attribution: []attribution.RunResult{{RunID: 9, Summary: d, Jobs: []attribution.JobResult{{Job: "Check", Decision: d}}}, {RunID: 10, Summary: d, Jobs: []attribution.JobResult{{Job: "Check", Decision: d}}}}}
	var buf bytes.Buffer
	if err := writeOutput(&buf, out, options{brief: true, maxLines: 200, maxBytes: 1 << 16}); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	if !strings.Contains(s, "attribution (Build #59): FLAKY [high] Check") || !strings.Contains(s, "attribution (Build #60): FLAKY") || !strings.Contains(s, "passed on the same commit: attempt 1 of this run") {
		t.Fatal(s)
	}
}
