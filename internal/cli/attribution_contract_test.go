package cli

import (
	"bytes"
	"encoding/json"
	"github.com/iamjaekim/gh-relay/internal/attribution"
	"github.com/iamjaekim/gh-relay/internal/model"
	"os"
	"strings"
	"testing"
)

func TestAttributionContract02(t *testing.T) {
	out := Output{SchemaVersion: SchemaVersion, Resolution: model.Resolution{Target: model.Target{Owner: "octo", Repo: "app", SHA: "head"}, Verdict: model.VerdictFailed, Runs: []model.Run{}, UnrelatedRuns: []model.Run{}, OtherChecks: []model.Check{}, Notes: []string{}}, Evidence: []model.RunEvidence{}, Limits: []string{}, Attribution: []attribution.RunResult{{RunID: 30, Summary: attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Reasons: []string{"Base not verified"}}, Jobs: []attribution.JobResult{{Job: "Backend", Decision: attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Reasons: []string{"Base not verified"}, Baseline: &attribution.Baseline{RunID: 24, RunNumber: 24, SHA: "base", Branch: "main", Job: "Backend", Conclusion: "success"}}}}, Limits: []string{}}}}
	var buf bytes.Buffer
	if err := writeOutput(&buf, out, options{json: true, maxLines: 1, maxBytes: 4096}); err != nil {
		t.Fatal(err)
	}
	golden := "testdata/output/attribution-0.2.json.golden"
	if os.Getenv("UPDATE_ATTRIBUTION_GOLDEN") == "1" {
		if err := os.WriteFile(golden, buf.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, buf.Bytes()) {
		t.Fatalf("0.2 golden differs: %s", golden)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"schema_version", "target", "verdict", "runs", "unrelated_runs", "other_checks", "notes", "evidence", "limits", "budget", "attribution"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("missing %s", k)
		}
	}
	var version string
	_ = json.Unmarshal(doc["schema_version"], &version)
	if version != "0.2" {
		t.Fatal(version)
	}
	if !strings.Contains(buf.String(), `"class":"UNKNOWN"`) || !strings.Contains(buf.String(), `"run_number":24`) {
		t.Fatal(buf.String())
	}
}
func TestAttributionBudgetFlagsOmittedCommitList(t *testing.T) {
	commits := []attribution.Commit{{SHA: "head", Subject: strings.Repeat("x", 10000)}}
	out := Output{SchemaVersion: SchemaVersion, Resolution: model.Resolution{Verdict: model.VerdictFailed}, Attribution: []attribution.RunResult{{RunID: 30, Jobs: []attribution.JobResult{{Job: "Backend", Decision: attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Reasons: []string{"Base unverified"}, Range: &attribution.CompareRange{BaseSHA: "a", HeadSHA: "b", Commits: commits, Complete: true}}}}, Limits: []string{}}}}
	var buf bytes.Buffer
	if err := writeOutput(&buf, out, options{json: true, maxLines: 1, maxBytes: 1500}); err != nil {
		t.Fatal(err)
	}
	var got Output
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Budget.Truncated || len(got.Budget.Omitted) == 0 || got.Attribution[0].Jobs[0].Decision.Range.Complete || got.Attribution[0].Jobs[0].Decision.Class != attribution.Unknown {
		t.Fatal(buf.String())
	}
	if !out.Attribution[0].Jobs[0].Decision.Range.Complete || len(out.Attribution[0].Jobs[0].Decision.Range.Commits) != 1 {
		t.Fatal("source mutated")
	}
}

func TestAttributionBudgetPreservesEvidenceMatches(t *testing.T) {
	out := Output{SchemaVersion: SchemaVersion, Resolution: model.Resolution{Verdict: model.VerdictFailed}, Attribution: []attribution.RunResult{{RunID: 30, Jobs: []attribution.JobResult{{Job: "Backend", Decision: attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Reasons: []string{"Base unverified"}, Range: &attribution.CompareRange{BaseSHA: "a", HeadSHA: "b", Files: []string{strings.Repeat("z", 10000)}, FilesComplete: true, FilesInEvidence: []string{"backend/src/failure.go"}, FilesInEvidenceComplete: true}}}}, Limits: []string{}}}}
	var buf bytes.Buffer
	if err := writeOutput(&buf, out, options{json: true, maxLines: 1, maxBytes: 1800}); err != nil {
		t.Fatal(err)
	}
	var got Output
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	r := got.Attribution[0].Jobs[0].Decision.Range
	if !got.Budget.Truncated || len(r.Files) != 0 || len(r.FilesInEvidence) != 1 || r.FilesInEvidenceComplete {
		t.Fatalf("unexpected range: %+v %s", r, buf.String())
	}
	if !out.Attribution[0].Jobs[0].Decision.Range.FilesComplete {
		t.Fatal("mutated original")
	}
}
func TestBriefShowsUnavailableCountNotZero(t *testing.T) {
	out := Output{SchemaVersion: SchemaVersion, Resolution: model.Resolution{Verdict: model.VerdictFailed}, Attribution: []attribution.RunResult{{RunID: 30, Jobs: []attribution.JobResult{{Job: "Backend", Decision: attribution.Decision{Class: attribution.Unknown, Strength: "unknown", Reasons: []string{"Base unverified"}, BaseUntestedReason: "relevant base unavailable"}}}}}}
	var buf bytes.Buffer
	if err := writeOutput(&buf, out, options{brief: true, maxLines: 100, maxBytes: 65536}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "base unverified count unavailable: relevant base unavailable") || strings.Contains(buf.String(), "base commits not verified in scan: 0") {
		t.Fatal(buf.String())
	}
}
