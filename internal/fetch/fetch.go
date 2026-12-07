// Package fetch loads job and step state and failure logs for a run
// (PRD 9.2). It prefers the failed step's own log, then the job log, then the
// run archive, and records where every line came from.
package fetch

import (
	"archive/zip"
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// Downloader returns raw bytes for an API path (see ghapi.Raw).
type Downloader interface {
	Download(path string) ([]byte, error)
}

// Fetcher reads one repository.
type Fetcher struct {
	API   ghapi.Getter
	Raw   Downloader
	Owner string
	Repo  string
	// Parallelism bounds concurrent downloads; MaxLogs optionally caps coverage.
	// Zero MaxLogs keeps all failed logs.
	Parallelism int
	MaxLogs     int
}

func (f *Fetcher) repo() string { return "repos/" + f.Owner + "/" + f.Repo }

type apiJob struct {
	ID          int64      `json:"id"`
	RunID       int64      `json:"run_id"`
	RunAttempt  int        `json:"run_attempt"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  *string    `json:"conclusion"`
	HTMLURL     string     `json:"html_url"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Steps       []struct {
		Number     int     `json:"number"`
		Name       string  `json:"name"`
		Status     string  `json:"status"`
		Conclusion *string `json:"conclusion"`
	} `json:"steps"`
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Jobs lists the jobs of a run's attempt (latest when attempt <= 0).
func (f *Fetcher) Jobs(runID int64, attempt int) ([]model.Job, error) {
	var jobs []model.Job
	for page := 1; page <= 10; page++ {
		p := fmt.Sprintf("%s/actions/runs/%d/jobs?per_page=100&page=%d", f.repo(), runID, page)
		if attempt > 0 {
			p = fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100&page=%d", f.repo(), runID, attempt, page)
		}
		var resp struct {
			Total int      `json:"total_count"`
			Jobs  []apiJob `json:"jobs"`
		}
		if err := f.API.Get(p, &resp); err != nil {
			return jobs, fmt.Errorf("jobs for run %d: %w", runID, err)
		}
		for _, j := range resp.Jobs {
			mj := model.Job{ID: j.ID, RunID: j.RunID, Attempt: j.RunAttempt, Name: j.Name, Status: j.Status,
				Conclusion: deref(j.Conclusion), URL: j.HTMLURL, StartedAt: j.StartedAt, CompletedAt: j.CompletedAt, Steps: []model.Step{}}
			for _, s := range j.Steps {
				mj.Steps = append(mj.Steps, model.Step{Number: s.Number, Name: s.Name, Status: s.Status, Conclusion: deref(s.Conclusion)})
			}
			jobs = append(jobs, mj)
		}
		if len(resp.Jobs) < 100 || len(jobs) >= resp.Total {
			break
		}
	}
	return jobs, nil
}

// StepLog returns the log for one step, falling back to the job log and the
// run archive. A running step yields a not_available_yet gap.
func (f *Fetcher) StepLog(job model.Job, step model.Step) (*model.Log, *model.LogGap) {
	if step.Status != "completed" {
		return nil, &model.LogGap{JobID: job.ID, Step: step.Number, Reason: "not_available_yet"}
	}
	body, err := f.Raw.Download(fmt.Sprintf("%s/actions/jobs/%d/steps/%d/logs", f.repo(), job.ID, step.Number))
	if err == nil {
		return &model.Log{Source: "step", JobID: job.ID, Step: step.Number, Lines: Lines(body), Complete: len(body) < ghapiMax()}, nil
	}
	firstErr := err
	// A timed-out download must not multiply into job/archive downloads.
	if ghapi.KindOf(err) == ghapi.KindTimeout {
		return nil, gapFor(job.ID, step.Number, err)
	}
	if job.Status == "completed" {
		if lg, gap := f.JobLog(job); gap == nil {
			lg.Note = fmt.Sprintf("step %d log unavailable (%s); showing the whole job log", step.Number, ghapi.KindOf(firstErr))
			return lg, nil
		} else if gap.Reason == string(ghapi.KindTimeout) {
			return nil, &model.LogGap{JobID: job.ID, Step: step.Number, Reason: gap.Reason, Detail: gap.Detail}
		}
		if lg := f.fromArchive(job, step); lg != nil {
			return lg, nil
		}
	}
	return nil, gapFor(job.ID, step.Number, firstErr)
}

// JobLog returns the whole job log (only assembled after the job finishes).
func (f *Fetcher) JobLog(job model.Job) (*model.Log, *model.LogGap) {
	if job.Status != "completed" {
		return nil, &model.LogGap{JobID: job.ID, Reason: "not_available_yet"}
	}
	body, err := f.Raw.Download(fmt.Sprintf("%s/actions/jobs/%d/logs", f.repo(), job.ID))
	if err != nil {
		return nil, gapFor(job.ID, 0, err)
	}
	return &model.Log{Source: "job", JobID: job.ID, Lines: Lines(body), Complete: len(body) < ghapiMax()}, nil
}

// fromArchive looks for the step inside the run's log archive. File layout is
// not documented, so the match is best effort and marked incomplete.
func (f *Fetcher) fromArchive(job model.Job, step model.Step) *model.Log {
	body, err := f.Raw.Download(fmt.Sprintf("%s/actions/runs/%d/attempts/%d/logs", f.repo(), job.RunID, max(job.Attempt, 1)))
	if err != nil {
		return nil
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil
	}
	want := strconv.Itoa(step.Number) + "_"
	for _, zf := range zr.File {
		dir, name := path.Split(zf.Name)
		if !strings.EqualFold(strings.TrimSuffix(dir, "/"), sanitizeJobName(job.Name)) || !strings.HasPrefix(name, want) {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil
		}
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(rc)
		rc.Close()
		return &model.Log{Source: "run_zip", JobID: job.ID, Step: step.Number, Lines: Lines(buf.Bytes()), Complete: false,
			Note: "matched by archive file name; mapping not guaranteed"}
	}
	return nil
}

var unsafeName = regexp.MustCompile(`[/\\:*?"<>|]`)

func sanitizeJobName(n string) string { return unsafeName.ReplaceAllString(n, "") }

func gapFor(jobID int64, step int, err error) *model.LogGap {
	kind := ghapi.KindOf(err)
	reason := string(kind)
	if kind == ghapi.KindOther {
		reason = "other"
	}
	return &model.LogGap{JobID: jobID, Step: step, Reason: reason, Detail: err.Error()}
}

func ghapiMax() int { return ghapi.MaxDownload }

var tsPrefix = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z ?`)

// Lines splits a log body, removing the BOM and per-line timestamps.
func Lines(body []byte) []string {
	s := strings.TrimPrefix(string(body), "\ufeff")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return []string{}
	}
	out := strings.Split(s, "\n")
	for i, l := range out {
		out[i] = tsPrefix.ReplaceAllString(strings.TrimPrefix(l, "\ufeff"), "")
	}
	return out
}
