package cli

import (
	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// maxAnalyzedRuns bounds API calls when many workflows failed on one commit.
const maxAnalyzedRuns = 3

// analyzeFailures fetches logs and ranks evidence for the failed runs.
func analyzeFailures(f *fetch.Fetcher, runs []model.Run) []model.RunEvidence {
	out := []model.RunEvidence{}
	for _, r := range orderRuns(runs) {
		if len(out) == maxAnalyzedRuns {
			break
		}
		if r.Status != "completed" || !(r.Conclusion == "failure" || r.Conclusion == "timed_out" || r.Conclusion == "startup_failure") {
			continue
		}
		re := model.RunEvidence{RunID: r.ID, Workflow: r.Workflow, URL: r.URL}
		data, err := f.Collect(r)
		if err != nil {
			re.Error = err.Error()
			re.Evidence = evidence.Analyze(model.RunData{})
		} else {
			re.Evidence = evidence.Analyze(data)
			re.Jobs = data.Jobs
		}
		out = append(out, re)
	}
	return out
}
