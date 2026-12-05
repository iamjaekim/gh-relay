// Package model holds the shared result types produced by the engine and
// consumed by every renderer (TUI, text, JSON).
package model

import "time"

// Verdict is the commit-level state across all workflow runs on a SHA.
type Verdict string

const (
	VerdictFailed        Verdict = "failed"
	VerdictRunning       Verdict = "running"
	VerdictPassed        Verdict = "passed"
	VerdictNeedsApproval Verdict = "needs_approval"
	VerdictNoRun         Verdict = "no_run"
	VerdictUnknown       Verdict = "unknown"
)

// LocalState describes the working copy relative to what CI could have checked.
type LocalState struct {
	InRepo   bool   `json:"in_repo"`
	Branch   string `json:"branch,omitempty"`
	Detached bool   `json:"detached"`
	Dirty    bool   `json:"dirty"`
	Unpushed bool   `json:"unpushed"`
	HeadSHA  string `json:"head_sha,omitempty"`
	// SkipCI is true when the HEAD commit message asks CI to skip it.
	SkipCI bool `json:"skip_ci"`
}

// Target is what Relay inspects.
type Target struct {
	PRNumber int        `json:"pr_number,omitempty"`
	Host     string     `json:"host"`
	Owner    string     `json:"owner"`
	Repo     string     `json:"repo"`
	SHA      string     `json:"sha"`
	Branch   string     `json:"branch,omitempty"`
	Source   string     `json:"source"` // run_id | local_head | branch | default_branch | pull_request_head
	Local    LocalState `json:"local"`
}

// Run is one workflow run (latest attempt unless noted).
type Run struct {
	ID             int64     `json:"id"`
	WorkflowID     int64     `json:"-"`
	PRBaseSHA      string    `json:"-"`
	PRBaseRef      string    `json:"-"`
	PRBaseRepo     string    `json:"-"`
	PRBaseRepoSame bool      `json:"-"`
	Number         int       `json:"run_number"`
	Attempt        int       `json:"attempt"`
	Workflow       string    `json:"workflow"`
	Event          string    `json:"event"`
	Status         string    `json:"status"`
	Conclusion     string    `json:"conclusion,omitempty"`
	HeadSHA        string    `json:"head_sha"`
	HeadBranch     string    `json:"head_branch,omitempty"`
	URL            string    `json:"url"`
	CreatedAt      time.Time `json:"created_at"`
}

// Check is a non-Actions check run or commit status on the target SHA.
type Check struct {
	Name     string `json:"name"`
	Source   string `json:"source"` // check_run | status
	App      string `json:"app,omitempty"`
	State    string `json:"state"` // pending | success | failure | neutral | skipped | error
	URL      string `json:"url,omitempty"`
	Required *bool  `json:"required"` // nil = unknown
}

// MergedPRChecks are checks on a merged PR's head, not on the target commit.
type MergedPRChecks struct {
	Number           int     `json:"number"`
	HeadSHA          string  `json:"head_sha"`
	Checks           []Check `json:"checks"`
	SkipCI           bool    `json:"skip_ci"`
	ChecksIncomplete bool    `json:"checks_incomplete,omitempty"`
}

// Resolution is the result of target selection.
type Resolution struct {
	Target  Target  `json:"target"`
	Verdict Verdict `json:"verdict"`
	Runs    []Run   `json:"runs"`
	// UnrelatedRuns ran on the same SHA but were not triggered by the commit
	// (schedule, issue_comment, ...). They are listed, never counted in Verdict.
	UnrelatedRuns  []Run           `json:"unrelated_runs"`
	OtherChecks    []Check         `json:"other_checks"`
	MergedPRChecks *MergedPRChecks `json:"merged_pr_checks,omitempty"`
	// History is the latest run on the same branch when no run exists for the SHA.
	// It is never the current verdict.
	History    *Run     `json:"history,omitempty"`
	Notes      []string `json:"notes"`
	NoRunGrace bool     `json:"-"` // Recent remote commit with no exact run yet.
}

// Step is one step of a job.
type Step struct {
	Number     int    `json:"number"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
}

// Job is one job of a run attempt.
type Job struct {
	ID          int64      `json:"id"`
	RunID       int64      `json:"run_id"`
	Attempt     int        `json:"attempt"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  string     `json:"conclusion,omitempty"`
	URL         string     `json:"url"`
	Steps       []Step     `json:"steps"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// Failed reports whether the job concluded as a failure.
func (j Job) Failed() bool {
	return j.Status == "completed" && (j.Conclusion == "failure" || j.Conclusion == "timed_out")
}

// FailedSteps returns steps that concluded as failures.
func (j Job) FailedSteps() []Step {
	var out []Step
	for _, s := range j.Steps {
		if s.Status == "completed" && (s.Conclusion == "failure" || s.Conclusion == "timed_out") {
			out = append(out, s)
		}
	}
	return out
}

// Log is downloaded log text with its provenance (PRD 9.2).
type Log struct {
	Source   string   `json:"source"` // step | job | run_zip
	JobID    int64    `json:"job_id"`
	Step     int      `json:"step,omitempty"` // 0 when the log covers the whole job
	Lines    []string `json:"-"`
	Complete bool     `json:"complete"` // false when truncated or mapping is uncertain
	Note     string   `json:"note,omitempty"`
}

// LogGap explains a log that could not be fetched.
type LogGap struct {
	JobID  int64  `json:"job_id"`
	Step   int    `json:"step,omitempty"`
	Reason string `json:"reason"` // not_available_yet | not_found | no_access | sso_required | rate_limited | network | other
	Detail string `json:"detail,omitempty"`
}

// RunData is a run with its jobs and the failure logs Relay could fetch.
type RunData struct {
	Run  Run      `json:"run"`
	Jobs []Job    `json:"jobs"`
	Logs []Log    `json:"-"`
	Gaps []LogGap `json:"log_gaps"`
}

// Candidate is one log line Relay considered as failure evidence.
type Candidate struct {
	JobID     int64    `json:"job_id"`
	Job       string   `json:"job"`
	Step      int      `json:"step,omitempty"`
	StepName  string   `json:"step_name,omitempty"`
	Source    string   `json:"source"` // step | job | run_zip
	Line      int      `json:"line"`   // 1-based within that log
	Text      string   `json:"text"`
	Context   []string `json:"context,omitempty"`
	Kind      string   `json:"kind"`
	Count     int      `json:"count"` // occurrences of the same signature in the log
	Reasons   []string `json:"reasons"`
	Score     int      `json:"-"`
	Signature string   `json:"-"`
	Heuristic bool     `json:"-"` // ranking relied on an inference, not a direct statement
}

// FailureGroup is one distinct failure signature and the jobs that share it.
type FailureGroup struct {
	Text string   `json:"text"`
	Jobs []string `json:"jobs"`
}

// DemotedJob is a failed job that is not used as evidence, with the reason.
type DemotedJob struct {
	Job    string `json:"job"`
	Reason string `json:"reason"`
}

// Strength describes how directly the logs support the primary evidence.
// It is not a probability that the root cause is correct.
type Strength string

const (
	StrengthHigh    Strength = "high"
	StrengthMedium  Strength = "medium"
	StrengthLow     Strength = "low"
	StrengthUnknown Strength = "unknown"
)

// Evidence is the ranked failure evidence for a run.
type Evidence struct {
	Primary         *Candidate     `json:"primary"`
	Supporting      []Candidate    `json:"supporting"`
	Strength        Strength       `json:"strength"`
	Reason          string         `json:"reason"`
	Groups          []FailureGroup `json:"groups"`
	Demoted         []DemotedJob   `json:"demoted"`
	ToolHints       []string       `json:"tool_hints"`
	External        []string       `json:"external"`
	Coverage        string         `json:"coverage"` // full | partial | none
	Limits          []string       `json:"limits"`
	OtherCandidates int            `json:"other_candidates"`
}

// RunEvidence pairs a failed run with its ranked evidence.
type RunEvidence struct {
	RunID    int64    `json:"run_id"`
	Workflow string   `json:"workflow"`
	URL      string   `json:"url"`
	Evidence Evidence `json:"evidence"`
	Jobs     []Job    `json:"-"`
	Error    string   `json:"error,omitempty"`
}
