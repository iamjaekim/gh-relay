package cli

import (
	"github.com/iamjaekim/gh-relay/internal/attribution"
	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/model"
)

const demoNotice = "DEMO: synthetic data, not your repository. Offline; no GitHub requests."

func (m *tuiModel) modeLabel(label string) string {
	if m.opts.demo {
		return "DEMO · " + label
	}
	return label
}

// demoSnapshot is authored synthetic data, not downloaded logs. Keep the real
// evidence engine and renderers so onboarding exercises the actual interface.
// There are no browser URLs or executable action hints for fictional run IDs.
func demoSnapshot() snapshotMsg {
	const head = "dddddddddddddddddddddddddddddddddddddddd"
	const base = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	r := model.Run{ID: 9100000030, Number: 30, Attempt: 1, Workflow: "CI", Event: "push", Status: "completed", Conclusion: "failure", HeadSHA: head, HeadBranch: "demo"}
	job := model.Job{ID: 9200000001, RunID: r.ID, Attempt: 1, Name: "API (test)", Status: "completed", Conclusion: "failure", Steps: []model.Step{
		{Number: 1, Name: "Install", Status: "completed", Conclusion: "success"},
		{Number: 2, Name: "Test", Status: "completed", Conclusion: "failure"},
	}}
	web := model.Job{ID: 9200000002, RunID: r.ID, Attempt: 1, Name: "Web (build)", Status: "completed", Conclusion: "success", Steps: []model.Step{
		{Number: 1, Name: "Install", Status: "completed", Conclusion: "success"},
		{Number: 2, Name: "Build", Status: "completed", Conclusion: "success"},
	}}
	data := model.RunData{Run: r, Jobs: []model.Job{job, web}, Gaps: []model.LogGap{}, Logs: []model.Log{{JobID: job.ID, Step: 2, Source: "step", Complete: true, Lines: []string{
		"> notes-api@1.0.0 test",
		"> jest --runInBand",
		"",
		"FAIL api/test/notes.test.ts",
		"  notes API",
		"    ✕ saves a note",
		"    ✕ lists saved notes",
		"",
		"  MongoServerSelectionError: Missing required sub-document 'driver' in the client metadata document",
		"    at connect (api/src/database.ts:18:9)",
		"",
		"  MongoServerSelectionError: Missing required sub-document 'driver' in the client metadata document",
		"    at connect (api/src/database.ts:18:9)",
		"",
		"Test Suites: 1 failed, 1 total",
		"Tests:       2 failed, 2 total",
		"##[error]Process completed with exit code 1.",
	}}}}
	baseline := &attribution.Baseline{RunID: 9100000024, RunNumber: 24, SHA: base, Branch: "main", Job: job.Name, Conclusion: "success"}
	decision := attribution.Decide(baseline, "", false)
	decision.Range = &attribution.CompareRange{
		BaseSHA: base, HeadSHA: head, Status: "ahead", Ahead: 2, Complete: true,
		Files: []string{"api/src/database.ts", "api/package-lock.json"}, FilesComplete: true,
		FilesInEvidence: []string{"api/src/database.ts"}, FilesInEvidenceComplete: true,
		Commits: []attribution.Commit{
			{SHA: "cccccccccccccccccccccccccccccccccccccccc", Subject: "Update database connection settings", Author: "Sample Developer"},
			{SHA: head, Subject: "Refresh API dependencies", Author: "Sample Developer"},
		},
	}
	attr := attribution.RunResult{RunID: r.ID, Summary: decision, Jobs: []attribution.JobResult{{Job: job.Name, Decision: decision}}, Limits: []string{"Synthetic history for the offline demo."}}
	out := Output{SchemaVersion: SchemaVersion, Demo: true, Resolution: model.Resolution{
		Target:  model.Target{Host: "github.com", Owner: "acme", Repo: "notes", SHA: head, Branch: "demo", Source: "demo"},
		Verdict: model.VerdictFailed, Runs: []model.Run{r}, UnrelatedRuns: []model.Run{}, OtherChecks: []model.Check{}, Notes: []string{"Synthetic failure and history. Quit demo; run gh relay in your checkout for live CI."},
	}, Evidence: []model.RunEvidence{{RunID: r.ID, Workflow: r.Workflow, Jobs: data.Jobs, Evidence: evidence.Analyze(data)}}, Limits: []string{}, Attribution: []attribution.RunResult{attr}}
	return snapshotMsg{data: tuiData{out: out, details: map[int64]model.RunData{r.ID: data}, errors: map[int64]string{}}}
}
