package fetch

import "github.com/iamjaekim/gh-relay/internal/model"

// Collect loads a run's jobs and the logs needed for failure evidence:
// every failed step of every failed job (or the job log when no step is
// marked failed), plus completed-step logs of failed jobs that are still
// running. Gaps record what could not be fetched and why.
func (f *Fetcher) Collect(run model.Run) (model.RunData, error) {
	data := model.RunData{Run: run, Logs: []model.Log{}, Gaps: []model.LogGap{}}
	jobs, err := f.Jobs(run.ID, run.Attempt)
	if err != nil {
		return data, err
	}
	data.Jobs = jobs
	for _, j := range jobs {
		steps := j.FailedSteps()
		switch {
		case len(steps) > 0:
			for _, s := range steps {
				if lg, gap := f.StepLog(j, s); gap != nil {
					data.Gaps = append(data.Gaps, *gap)
				} else {
					data.Logs = append(data.Logs, *lg)
				}
			}
		case j.Failed():
			// Failed without a failed step (setup or runner problems).
			if lg, gap := f.JobLog(j); gap != nil {
				data.Gaps = append(data.Gaps, *gap)
			} else {
				data.Logs = append(data.Logs, *lg)
			}
		}
	}
	return data, nil
}
