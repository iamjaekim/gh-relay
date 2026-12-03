package attribution

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// Flaky means the same job both passed and failed on the same commit.
const Flaky Class = "FLAKY"

// flakyBudget caps the extra requests used only for flaky checks. They are made
// only when a retry or a sibling run on the same commit can exist.
const flakyBudget = 3

// FlakyEvidence is the passing execution that contradicts the failure.
type FlakyEvidence struct {
	Source     string `json:"source"` // attempt | run
	RunID      int64  `json:"run_id"`
	RunNumber  int    `json:"run_number"`
	Attempt    int    `json:"attempt"`
	Event      string `json:"event"`
	Conclusion string `json:"conclusion"`
}

type flakyHit struct {
	ev       FlakyEvidence
	strength string
	reason   string
}

type jobList struct {
	Total int `json:"total_count"`
	Jobs  []struct {
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	} `json:"jobs"`
}

// passed reports a single, completed, successful job with this exact name.
// Duplicate names or a truncated listing are never treated as a pass.
func (l jobList) passed(name string) bool {
	if l.Total > len(l.Jobs) {
		return false
	}
	n, ok := 0, false
	for _, j := range l.Jobs {
		if j.Name == name && j.Status == "completed" {
			n++
			ok = j.Conclusion == "success"
		}
	}
	return n == 1 && ok
}

// sameCode reports events whose checkout is exactly the run's head SHA. Pull
// request runs test a merge commit, so separate PR runs are not compared.
func sameCode(event string) bool {
	switch event {
	case "push", "workflow_dispatch", "schedule":
		return true
	}
	return false
}

// detectFlaky looks for the same job passing on the same commit: an earlier
// attempt of this run (re-runs keep the original SHA), or another completed run
// of the same workflow on the same head SHA. A single failure is never flaky.
func detectFlaky(api ghapi.Getter, repo string, run model.Run, names []string) (map[string]flakyHit, []string) {
	hits := map[string]flakyHit{}
	var limits []string
	if api == nil || len(names) == 0 {
		return hits, limits
	}
	a := limitedAPI{api: api, max: flakyBudget}
	pending := func() bool { return len(hits) < len(names) }
	for k := run.Attempt - 1; k >= 1 && k >= run.Attempt-2 && pending(); k-- {
		var l jobList
		if err := a.get(fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100&page=1", repo, run.ID, k), &l); err != nil {
			limits = append(limits, "Earlier attempt history unavailable; flaky check incomplete.")
			break
		}
		for _, n := range names {
			if _, done := hits[n]; !done && l.passed(n) {
				hits[n] = flakyHit{
					ev:       FlakyEvidence{Source: "attempt", RunID: run.ID, RunNumber: run.Number, Attempt: k, Event: run.Event, Conclusion: "success"},
					strength: "high",
					reason:   fmt.Sprintf("The same job passed on attempt %d of this run and failed on attempt %d, on the same commit.", k, max(run.Attempt, 1)),
				}
			}
		}
	}
	if !pending() || !sameCode(run.Event) || run.WorkflowID == 0 || run.HeadSHA == "" {
		return hits, limits
	}
	var siblings struct {
		Runs []struct {
			ID         int64  `json:"id"`
			Number     int    `json:"run_number"`
			Attempt    int    `json:"run_attempt"`
			HeadSHA    string `json:"head_sha"`
			Event      string `json:"event"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"workflow_runs"`
	}
	p := fmt.Sprintf("%s/actions/workflows/%d/runs?head_sha=%s&status=completed&per_page=20", repo, run.WorkflowID, url.QueryEscape(run.HeadSHA))
	if err := a.get(p, &siblings); err != nil {
		limits = append(limits, "Same-commit run history unavailable; flaky check incomplete.")
		return hits, limits
	}
	for _, s := range siblings.Runs {
		if s.ID == run.ID || !strings.EqualFold(s.HeadSHA, run.HeadSHA) || s.Status != "completed" || s.Conclusion != "success" || !sameCode(s.Event) {
			continue
		}
		attempt := max(s.Attempt, 1)
		var l jobList
		if err := a.get(fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100&page=1", repo, s.ID, attempt), &l); err != nil {
			limits = append(limits, "Same-commit run jobs unavailable; flaky check incomplete.")
			break
		}
		for _, n := range names {
			if _, done := hits[n]; done || !l.passed(n) {
				continue
			}
			h := flakyHit{
				ev:       FlakyEvidence{Source: "run", RunID: s.ID, RunNumber: s.Number, Attempt: attempt, Event: s.Event, Conclusion: "success"},
				strength: "high",
				reason:   fmt.Sprintf("The same job passed in %s #%d (%s) on the same commit.", firstNonEmpty(run.Workflow, "run"), s.Number, s.Event),
			}
			if s.Event == "workflow_dispatch" || run.Event == "workflow_dispatch" {
				h.strength = "medium"
				h.reason += " Manual dispatch inputs may differ, so this is weaker."
			}
			hits[n] = h
		}
		// One sibling job listing only: newest passing run first, bounded budget.
		break
	}
	return hits, limits
}

// applyFlaky overrides the base comparison for jobs that passed on the same
// commit. The base baseline and range stay attached as context.
func applyFlaky(out *RunResult, hits map[string]flakyHit) {
	for i := range out.Jobs {
		h, ok := hits[out.Jobs[i].Job]
		if !ok {
			continue
		}
		d := &out.Jobs[i].Decision
		prior := d.Reasons
		ev := h.ev
		d.Class = Flaky
		d.Strength = h.strength
		d.Flaky = &ev
		d.Reasons = []string{h.reason}
		if len(prior) > 0 {
			d.Reasons = append(d.Reasons, "Base comparison is context only: "+strings.Join(prior, " "))
		}
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
