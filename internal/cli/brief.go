package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/iamjaekim/gh-relay/internal/model"
)

var verdictLabel = map[model.Verdict]string{
	model.VerdictFailed:        "FAILED",
	model.VerdictRunning:       "RUNNING",
	model.VerdictPassed:        "PASSED",
	model.VerdictNeedsApproval: "NEEDS APPROVAL",
	model.VerdictNoRun:         "NO RUN",
	model.VerdictUnknown:       "UNKNOWN",
}

func runMark(r model.Run) string {
	switch {
	case r.Status != "completed":
		return "●"
	case r.Conclusion == "success":
		return "✓"
	case r.Conclusion == "skipped" || r.Conclusion == "neutral":
		return "-"
	default:
		return "✗"
	}
}

func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// writeBrief prints the plain-text summary used by --brief and non-TTY output.
func writeBrief(w io.Writer, res model.Resolution, evs []model.RunEvidence) {
	t := res.Target
	where := shortSHA(t.SHA)
	if t.PRNumber > 0 {
		where = fmt.Sprintf("PR #%d · ", t.PRNumber) + where
	}
	if t.Branch != "" {
		where += " on " + t.Branch
	}
	fmt.Fprintln(w, strings.TrimRight(fmt.Sprintf("%s  %s/%s @ %s", verdictLabel[res.Verdict], t.Owner, t.Repo, where), " \t"))
	passed := 0
	for _, r := range orderRuns(res.Runs) {
		if r.Status == "completed" && (r.Conclusion == "success" || r.Conclusion == "skipped" || r.Conclusion == "neutral") {
			passed++
			if passed > 3 {
				continue
			}
		}
		state := r.Conclusion
		if r.Status != "completed" {
			state = r.Status
		}
		attempt := ""
		if r.Attempt > 1 {
			attempt = fmt.Sprintf(" attempt %d", r.Attempt)
		}
		fmt.Fprintln(w, strings.TrimRight(fmt.Sprintf("  %s %s #%d%s (%s, %s)  %s", runMark(r), clip(r.Workflow, 60), r.Number, attempt, r.Event, state, r.URL), " \t"))
	}
	if passed > 3 {
		fmt.Fprintf(w, "  + %d more passed\n", passed-3)
	}
	for _, re := range evs {
		writeEvidence(w, re, res.Target.Source == "demo")
	}
	if ctx := res.MergedPRChecks; ctx != nil {
		for _, line := range mergedPRLines(ctx) {
			fmt.Fprintln(w, "  "+line)
		}
	}
	if res.History != nil {
		h := res.History
		fmt.Fprintf(w, "  history: %s #%d on %s was %s (not the current commit)\n", clip(h.Workflow, 60), h.Number, shortSHA(h.HeadSHA), firstNonEmpty(h.Conclusion, h.Status))
	}
	if len(res.OtherChecks) > 0 {
		parts := make([]string, 0, len(res.OtherChecks))
		for _, c := range res.OtherChecks {
			parts = append(parts, c.Name+" "+c.State)
		}
		fmt.Fprintf(w, "  other checks: %s\n", strings.Join(parts, ", "))
	}
	for _, n := range res.Notes {
		fmt.Fprintf(w, "  note: %s\n", n)
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// orderRuns lists failures first, then running, then the rest, keeping recency order within each group.
func orderRuns(runs []model.Run) []model.Run {
	rank := func(r model.Run) int {
		switch {
		case r.Status == "completed" && (r.Conclusion == "failure" || r.Conclusion == "timed_out" || r.Conclusion == "startup_failure"):
			return 0
		case r.Status != "completed":
			return 1
		case r.Conclusion == "success" || r.Conclusion == "skipped" || r.Conclusion == "neutral":
			return 3
		}
		return 2
	}
	out := append([]model.Run(nil), runs...)
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

func writeEvidence(w io.Writer, re model.RunEvidence, demo bool) {
	ev := re.Evidence
	if re.Error != "" {
		fmt.Fprintf(w, "  %s: could not load jobs: %s\n", re.Workflow, re.Error)
		return
	}
	if ev.Primary == nil {
		fmt.Fprintf(w, "  %s: no evidence (%s)\n", re.Workflow, ev.Reason)
		for _, l := range ev.Limits {
			fmt.Fprintf(w, "    limit: %s\n", l)
		}
		return
	}
	p := ev.Primary
	where := p.Job
	if p.StepName != "" {
		where += " › " + clip(p.StepName, 60)
	}
	fmt.Fprintf(w, "\n  evidence [%s] %s\n", ev.Strength, p.Text)
	fmt.Fprintf(w, "    at   %s, %s log line %d\n", where, p.Source, p.Line)
	fmt.Fprintf(w, "    why  %s\n", ev.Reason)
	for _, c := range ev.Supporting {
		fmt.Fprintf(w, "    also %s\n", strings.TrimSpace(c.Text))
	}
	if len(ev.Groups) > 1 {
		fmt.Fprintf(w, "    %d distinct failures across jobs\n", len(ev.Groups))
	}
	for _, g := range ev.Groups {
		if len(g.Jobs) > 1 {
			fmt.Fprintf(w, "    same failure in %s\n", strings.Join(g.Jobs, ", "))
		}
	}
	for _, h := range ev.ToolHints {
		fmt.Fprintf(w, "    tool hint: %s\n", h)
	}
	for _, e := range ev.External {
		fmt.Fprintf(w, "    details: %s\n", e)
	}
	for _, d := range ev.Demoted {
		fmt.Fprintf(w, "    ignored: %s (%s)\n", d.Job, d.Reason)
	}
	if ev.OtherCandidates > 0 {
		if demo {
			fmt.Fprintf(w, "    %d other candidate lines; use l in the demo TUI to explore logs\n", ev.OtherCandidates)
		} else {
			fmt.Fprintf(w, "    %d other candidate lines; see `gh relay logs %d`\n", ev.OtherCandidates, re.RunID)
		}
	}
}

func mergedPRLines(ctx *model.MergedPRChecks) []string {
	lines := []string{fmt.Sprintf("Merged PR context (not this commit): checks in PR #%d on %s", ctx.Number, shortSHA(ctx.HeadSHA))}
	for _, c := range ctx.Checks {
		lines = append(lines, "  "+clip(c.Name, 60)+" · "+c.State)
	}
	if ctx.SkipCI {
		lines = append(lines, "  PR head asks CI to skip it ([skip ci]).")
	}
	if ctx.ChecksIncomplete {
		lines = append(lines, "  Some PR-head checks could not be loaded.")
	} else if len(ctx.Checks) == 0 {
		lines = append(lines, "  No checks reported on the PR head.")
	}
	return lines
}
