package cli

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/iamjaekim/gh-relay/internal/attribution"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// The first screen answers three questions in plain English before any jargon:
// what happened, where to look, and what to do next.

// runVerb describes a run's state as a short verb phrase.
func runVerb(r model.Run) string {
	switch r.Status {
	case "queued", "pending", "requested":
		return "is queued"
	case "waiting":
		return "is waiting"
	case "completed":
	default:
		return "is running"
	}
	switch r.Conclusion {
	case "success":
		return "passed"
	case "failure":
		return "failed"
	case "timed_out":
		return "timed out"
	case "cancelled":
		return "was cancelled"
	case "action_required":
		return "needs approval"
	case "skipped":
		return "was skipped"
	case "startup_failure":
		return "failed to start"
	case "neutral":
		return "finished (neutral)"
	case "stale":
		return "is stale"
	}
	return "finished: " + safe(r.Conclusion)
}

func conclusionVerb(c string) string {
	switch c {
	case "success":
		return "passed"
	case "failure":
		return "failed"
	case "":
		return "finished"
	}
	return safe(c)
}

// situation is the one-sentence answer shown when there is no evidence card.
func situation(r model.Run, failedJobs int) string {
	switch {
	case r.Status != "completed" && failedJobs > 0:
		return fmt.Sprintf("%d job(s) already failed; their logs appear once the failed step finishes.", failedJobs)
	case r.Status != "completed":
		return "Nothing has failed yet. This screen updates by itself."
	case r.Conclusion == "success":
		return "Every job passed. Nothing to fix on this commit."
	case r.Conclusion == "skipped" || r.Conclusion == "neutral":
		return "No job failed."
	case r.Conclusion == "action_required":
		return "Jobs will not start until someone approves the run on GitHub."
	case r.Conclusion == "cancelled":
		return "It stopped before finishing, so there may be no failure to inspect."
	}
	return ""
}

// unknownDetail explains an UNKNOWN attribution without internal terms.
func unknownDetail(wf string, d attribution.Decision) string {
	if st := d.Streak; st != nil && st.ObservedFailedRuns > 1 {
		at := ""
		if !st.BoundaryObserved {
			at = "at least "
		}
		return fmt.Sprintf("failing since %s #%d · %s%d runs", wf, st.OldestRunNumber, at, st.ObservedFailedRuns)
	}
	if b := d.Baseline; b != nil {
		return fmt.Sprintf("not sure it's new · %s #%d %s, but it is not a verified base", wf, b.RunNumber, conclusionVerb(b.Conclusion))
	}
	return "not sure it's new · no earlier run to compare"
}

// nextSteps lists at most three concrete actions for the selected run, each
// with the key that does it. The footer keeps the full key list.
func (m *tuiModel) nextSteps(r model.Run, ev *model.Evidence, add func(string)) {
	th := m.th
	key := th.fg(th.accent).Bold(true)
	var steps [][2]string
	jobs := m.focusJobs()
	if len(jobs) > 0 {
		j := jobs[min(m.focus, len(jobs)-1)]
		switch {
		case !jobHasFailureLog(j):
		case ev != nil && ev.Primary != nil && ev.Primary.Job == j.Name:
			steps = append(steps, [2]string{"enter", "read the full log at this line"})
		default:
			steps = append(steps, [2]string{"enter", "read the log of " + safe(j.Name)})
		}
	} else if len(m.allJobs()) == 0 && m.logsAvailable(r) && r.Status == "completed" && r.Conclusion != "action_required" {
		steps = append(steps, [2]string{"enter", "read the failed logs"})
	}
	if m.rangeAvailable(r) {
		what := "see the commits and files since the compared run"
		if d, _ := m.attrDecision(r.ID, ev); d != nil && d.Baseline != nil {
			what = fmt.Sprintf("see what changed since %s #%d", safe(firstNonEmpty(r.Workflow, "run")), d.Baseline.RunNumber)
		}
		steps = append(steps, [2]string{"c", what})
	}
	steps = append(steps, [2]string{"y", "preview a shareable failure summary"})
	if !m.opts.demo {
		hint := runActionHint(r, m.data.details[r.ID])
		switch {
		case r.Conclusion == "action_required" && r.ID > 0:
			steps = append(steps, [2]string{"o", "open GitHub to approve it"})
		case strings.HasPrefix(hint, "Rerun manually: "):
			steps = append(steps, [2]string{"↻", "to retry only the failed jobs, run " + strings.TrimPrefix(hint, "Rerun manually: ")})
		}
	}
	if len(steps) == 0 {
		return
	}
	add("  " + th.rule(max(4, m.contentWidth()-4), "NEXT"))
	maxSteps := 3
	if m.compactScreen() {
		maxSteps = 2
	}
	for _, s := range steps[:min(maxSteps, len(steps))] {
		k := key.Render(s[0])
		add("  " + k + strings.Repeat(" ", max(1, 7-lipgloss.Width(k))) + s[1])
	}
}

// contentWidth is the width of the left column of the first screen.
func (m *tuiModel) contentWidth() int {
	w := m.width
	if w < 1 {
		w = 80
	}
	if w >= 110 {
		w -= runsPanelWidth + 1
	}
	return w
}
