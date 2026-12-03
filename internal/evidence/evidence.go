// Package evidence ranks failure evidence from fetched logs (PRD 9.3–9.4).
// It prefers the tool's own specific message in the failed step, puts the
// first error ahead of its repeated consequences, ignores summary jobs that
// only fail because other jobs failed, and labels how directly the logs
// support the result. It never claims a root cause.
package evidence

import (
	"fmt"
	"sort"
	"strings"

	"github.com/iamjaekim/gh-relay/internal/model"
)

const aggregatorThreshold = 50

type logScan struct {
	log  model.Log
	scan *scan
	job  model.Job
	best *model.Candidate
}

// Analyze ranks the evidence in a run's fetched failure logs.

// NotComparedLimit is reported by the evidence engine, which never compares
// runs itself. Attribution may answer it later; renderers can then drop it.
const NotComparedLimit = "not compared with the last successful run yet"

func Analyze(d model.RunData) model.Evidence {
	ev := model.Evidence{Supporting: []model.Candidate{}, Groups: []model.FailureGroup{}, Demoted: []model.DemotedJob{},
		ToolHints: []string{}, External: []string{}, Limits: []string{}, Strength: model.StrengthUnknown, Coverage: "none"}
	jobs := map[int64]model.Job{}
	for _, j := range d.Jobs {
		jobs[j.ID] = j
	}
	for _, g := range d.Gaps {
		ev.Limits = append(ev.Limits, fmt.Sprintf("%s: log unavailable (%s)", label(jobs[g.JobID], g.Step), g.Reason))
	}
	if len(d.Logs) == 0 {
		if len(d.Jobs) == 0 && d.Run.ID != 0 {
			ev.Reason = "the run has no jobs; it likely failed before any job started (for example an invalid workflow file or a job that needs approval)"
			return ev
		}
		if len(d.Gaps) == 0 {
			ev.Reason = "no failed steps"
		} else {
			ev.Reason = "failure logs could not be fetched"
		}
		return ev
	}

	var scans []*logScan
	for _, lg := range d.Logs {
		if lg.Source == "job" {
			lg = lastSection(lg)
			ev.Limits = append(ev.Limits, fmt.Sprintf("%s: step log unavailable, used the last section of the job log", jobs[lg.JobID].Name))
		}
		if !lg.Complete {
			ev.Limits = append(ev.Limits, fmt.Sprintf("%s: log is partial", label(jobs[lg.JobID], lg.Step)))
		}
		s := extract(lg)
		adjust(s)
		ls := &logScan{log: lg, scan: s, job: jobs[lg.JobID]}
		for _, c := range s.cands {
			c.Job = ls.job.Name
			c.StepName = stepName(ls.job, lg.Step)
		}
		sortCands(s.cands)
		if len(s.cands) > 0 {
			ls.best = s.cands[0]
		}
		scans = append(scans, ls)
	}

	// Summary jobs ("fail if any required job failed") carry no diagnostics
	// of their own. Demote them when another failed job has real evidence.
	strongElsewhere := func(self *logScan) bool {
		for _, o := range scans {
			if o != self && o.job.ID != self.job.ID && o.best != nil && o.best.Score >= aggregatorThreshold {
				return true
			}
		}
		return false
	}
	var active []*logScan
	demoted := map[int64]bool{}
	for _, ls := range scans {
		if (ls.best == nil || ls.best.Score < aggregatorThreshold) && strongElsewhere(ls) {
			if !demoted[ls.job.ID] {
				ev.Demoted = append(ev.Demoted, model.DemotedJob{Job: ls.job.Name, Reason: "no diagnostics of its own; it fails because other jobs failed"})
				demoted[ls.job.ID] = true
			}
			continue
		}
		active = append(active, ls)
	}

	var pool []*model.Candidate
	owner := map[*model.Candidate]*logScan{}
	for _, ls := range active {
		for _, c := range ls.scan.cands {
			pool = append(pool, c)
			owner[c] = ls
		}
	}
	sortCands(pool)
	ev.Coverage = "full"
	if len(d.Gaps) > 0 {
		ev.Coverage = "partial"
	}
	for _, ls := range scans {
		if !ls.log.Complete || ls.log.Source != "step" {
			ev.Coverage = "partial"
		}
	}
	if len(pool) == 0 {
		ev.Reason = "no recognizable error lines in the failed steps"
		return ev
	}

	p := pool[0]
	primary := *p
	ev.Primary = &primary
	pls := owner[p]
	ev.ToolHints = append(ev.ToolHints, pls.scan.hints...)
	ev.External = append(ev.External, pls.scan.external...)

	// Supporting: the next distinct line from the same log, then its summary.
	var second *model.Candidate
	for _, c := range pool[1:] {
		if c.Signature == p.Signature {
			continue
		}
		if second == nil {
			second = c
		}
		if owner[c] == pls && len(ev.Supporting) == 0 && c.Score >= aggregatorThreshold {
			ev.Supporting = append(ev.Supporting, *c)
		}
	}
	if pls.scan.summary != nil {
		sm := *pls.scan.summary
		sm.Job, sm.StepName = pls.job.Name, stepName(pls.job, pls.log.Step)
		ev.Supporting = append(ev.Supporting, sm)
	}
	ev.OtherCandidates = len(pool) - 1 - countFromPool(ev.Supporting)

	// One group per distinct primary signature across active jobs (matrix legs, retries).
	groupIdx := map[string]int{}
	for _, ls := range active {
		if ls.best == nil {
			continue
		}
		if i, ok := groupIdx[ls.best.Signature]; ok {
			if !contains(ev.Groups[i].Jobs, ls.job.Name) {
				ev.Groups[i].Jobs = append(ev.Groups[i].Jobs, ls.job.Name)
			}
			continue
		}
		groupIdx[ls.best.Signature] = len(ev.Groups)
		ev.Groups = append(ev.Groups, model.FailureGroup{Text: ls.best.Text, Jobs: []string{ls.job.Name}})
	}

	ev.Strength, ev.Reason = strength(p, second, pls, len(ev.External) > 0)
	ev.Limits = append(ev.Limits, NotComparedLimit)
	return ev
}

func strength(p, second *model.Candidate, ls *logScan, external bool) (model.Strength, string) {
	reason := describe(p)
	switch {
	case p.Score < 55:
		return model.StrengthLow, reason + "; only generic messages were found"
	case external:
		return model.StrengthLow, reason + "; the tool says the details are outside this log"
	case !ls.log.Complete || ls.log.Source != "step":
		return model.StrengthLow, reason + "; the log is partial or not mapped to the failed step"
	case p.Heuristic:
		return model.StrengthMedium, reason
	case second != nil && p.Score-second.Score < 15:
		return model.StrengthMedium, reason + "; other errors are close in rank"
	}
	return model.StrengthHigh, reason
}

func describe(c *model.Candidate) string {
	if len(c.Reasons) > 0 {
		return strings.Join(c.Reasons, "; ")
	}
	switch c.Kind {
	case "diagnostic":
		return "the analyzer's error in the failed step"
	case "conclusion":
		return "the tool's conclusion in the failed step"
	case "annotation":
		return "error annotation in the failed step"
	case "tail":
		return "the tool's last specific message before the step exited"
	case "tool_error":
		return "the tool's error in the failed step"
	case "assertion":
		return "the failing test assertion in the failed step"
	}
	return "first matching error in the failed step"
}

func adjust(s *scan) {
	var firstErr *model.Candidate
	for _, c := range s.cands {
		if reSpecific.MatchString(c.Text) {
			c.Score += 15
		}
		if reGeneric.MatchString(c.Text) {
			c.Score -= 30
		}
		if c.Kind != "diagnostic" && rootPhrases.MatchString(c.Text) {
			c.Score += 15
			c.Heuristic = true
			c.Reasons = append(c.Reasons, "missing file or module usually causes the other errors")
		}
		if firstErr == nil && (c.Kind == "exception" || c.Kind == "error") {
			firstErr = c
		}
	}
	if firstErr != nil && len(s.cands) > 1 {
		firstErr.Score += 10
		firstErr.Reasons = append(firstErr.Reasons, "first error in the failed step")
	}
	// Repeated errors after an earlier, different error are usually consequences.
	for _, c := range s.cands {
		if c.Count < 3 {
			continue
		}
		for _, e := range s.cands {
			if e.Line < c.Line && e.Signature != c.Signature && (e.Kind == "exception" || e.Kind == "error" || e.Kind == "annotation") {
				c.Score -= 25
				c.Reasons = append(c.Reasons, fmt.Sprintf("repeated %d× after an earlier error", c.Count))
				break
			}
		}
	}
	if s.total >= 2 && s.failed == s.total && s.firstSuite >= 0 {
		for _, c := range s.cands {
			if c.Line-1 < s.firstSuite && (c.Kind == "exception" || c.Kind == "error") {
				c.Score += 20
				c.Heuristic = true
				c.Reasons = append(c.Reasons, fmt.Sprintf("every test failed (%d/%d), so a shared setup error is more likely than one test", s.failed, s.total))
			}
		}
	}
	if n := s.severity["error"]; n > 1 {
		for _, c := range s.cands {
			if c.Kind == "diagnostic" {
				c.Reasons = append(c.Reasons, fmt.Sprintf("%d analyzer errors in total", n))
				break
			}
		}
	}
}

func sortCands(cs []*model.Candidate) {
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].Score != cs[j].Score {
			return cs[i].Score > cs[j].Score
		}
		return cs[i].Line < cs[j].Line
	})
}

// lastSection keeps the part of a whole-job log that belongs to the step
// that ran last (the one ending at the final exit-code line).
func lastSection(lg model.Log) model.Log {
	end := len(lg.Lines)
	for i := len(lg.Lines) - 1; i >= 0; i-- {
		if reAnchor.MatchString(strings.TrimSpace(lg.Lines[i])) {
			end = i + 1
			break
		}
	}
	start := 0
	for i := end - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lg.Lines[i]), "##[group]Run ") {
			start = i
			break
		}
	}
	out := lg
	out.Lines = lg.Lines[start:end]
	out.Complete = false
	return out
}

func stepName(j model.Job, n int) string {
	for _, s := range j.Steps {
		if s.Number == n {
			return s.Name
		}
	}
	return ""
}

func label(j model.Job, step int) string {
	if n := stepName(j, step); n != "" {
		return j.Name + " › " + n
	}
	return j.Name
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func countFromPool(sup []model.Candidate) int {
	n := 0
	for _, c := range sup {
		if c.Kind != "summary" {
			n++
		}
	}
	return n
}
