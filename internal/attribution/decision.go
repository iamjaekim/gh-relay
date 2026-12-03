// Package attribution compares observed CI results without making causal claims.
package attribution

import "strings"

type Class string

const (
	Unknown    Class = "UNKNOWN"
	New        Class = "NEW"
	AlsoOnBase Class = "ALSO_ON_BASE"
)

type Baseline struct {
	RunID      int64  `json:"run_id"`
	RunNumber  int    `json:"run_number"`
	SHA        string `json:"sha"`
	Branch     string `json:"branch"`
	Job        string `json:"job"`
	Conclusion string `json:"conclusion"`
}

type Commit struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject"`
	Author  string `json:"author,omitempty"`
}
type CompareRange struct {
	BaseSHA                 string   `json:"base_sha"`
	HeadSHA                 string   `json:"head_sha"`
	Status                  string   `json:"status"`
	Ahead                   int      `json:"ahead_by"`
	Behind                  int      `json:"behind_by"`
	Commits                 []Commit `json:"commits"`
	Complete                bool     `json:"complete"`
	Files                   []string `json:"files,omitempty"`
	FilesComplete           bool     `json:"files_complete"`
	FilesInEvidence         []string `json:"files_in_evidence"`
	FilesInEvidenceComplete bool     `json:"files_in_evidence_complete"`
}

// RedStreak is observational, not proof of the first bad commit.
type RedStreak struct {
	ObservedFailedRuns int    `json:"observed_failed_runs"`
	OldestRunID        int64  `json:"oldest_run_id"`
	OldestRunNumber    int    `json:"oldest_run_number"`
	OldestSHA          string `json:"oldest_sha"`
	BoundaryObserved   bool   `json:"boundary_observed"`
}

type Decision struct {
	Class               Class          `json:"class"`
	Strength            string         `json:"strength"`
	Reasons             []string       `json:"reasons"`
	Baseline            *Baseline      `json:"baseline,omitempty"`
	Range               *CompareRange  `json:"range,omitempty"`
	Streak              *RedStreak     `json:"red_streak,omitempty"`
	BaseUntestedCommits *int           `json:"base_untested_commits"`
	BaseUntestedReason  string         `json:"base_untested_reason,omitempty"`
	Flaky               *FlakyEvidence `json:"flaky,omitempty"`
}

// Decide requires verified identity, freshness and execution of the base job.
// A filename match or an older passing run cannot prove which commit caused a failure.
func Decide(base *Baseline, relevantBaseSHA string, sameSignature bool) Decision {
	d := Decision{Class: Unknown, Strength: "unknown", Baseline: base, Reasons: []string{}, BaseUntestedReason: "relevant base or executed baseline is unavailable"}
	if base == nil {
		d.Reasons = append(d.Reasons, "No comparable executed base job was found.")
		return d
	}
	if relevantBaseSHA == "" {
		d.Reasons = append(d.Reasons, "The relevant base commit could not be verified; the older run is context only.")
		return d
	}
	if base.SHA == "" || !strings.EqualFold(base.SHA, relevantBaseSHA) {
		d.Reasons = append(d.Reasons, "The base job was not verified at the relevant base commit; the older run is context only.")
		return d
	}
	switch base.Conclusion {
	case "success":
		d.Class = New
		d.Strength = "medium"
		d.Reasons = append(d.Reasons, "The matching base job passed; this job failed on the inspected commit. This does not establish cause.")
	case "failure", "timed_out":
		d.Class = AlsoOnBase
		d.Strength = "medium"
		d.Reasons = append(d.Reasons, "The matching job also failed on the verified base commit.")
		if sameSignature {
			d.Strength = "high"
			d.Reasons = append(d.Reasons, "The observed failure signatures match.")
		}
	default:
		d.Reasons = append(d.Reasons, "The matching base job did not execute with a usable conclusion.")
	}
	return d
}
