package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/iamjaekim/gh-relay/internal/model"
	"github.com/spf13/cobra"
)

// OutputBudget describes serialization omissions, separately from log coverage.
type OutputBudget struct {
	MaxLines  int      `json:"max_lines"`
	MaxBytes  int      `json:"max_bytes"`
	Truncated bool     `json:"truncated"`
	Compacted bool     `json:"compacted"`
	Omitted   []string `json:"omitted"`
}

func explainCmd(opts *options, stdout io.Writer, deps Deps) *cobra.Command {
	return &cobra.Command{Use: "explain <run-id>", Short: "Explain a run with the shared evidence engine", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return &exitError{ExitUsage, fmt.Errorf("run ID must be a positive integer: %q", args[0])}
		}
		if opts.runID != 0 && opts.runID != id {
			return &exitError{ExitUsage, fmt.Errorf("positional run ID conflicts with --run")}
		}
		if opts.branch != "" {
			return &exitError{ExitUsage, fmt.Errorf("explain accepts a run ID, not --branch")}
		}
		copy := *opts
		copy.runID = id
		return root(copy, stdout, deps)
	}}
}

func ciExitCode(v model.Verdict) int {
	switch v {
	case model.VerdictPassed:
		return ExitOK
	case model.VerdictFailed:
		return ExitCIFailed
	case model.VerdictRunning, model.VerdictNeedsApproval:
		return ExitCIPending
	default:
		return ExitCIUnknown
	}
}

func writeOutput(w io.Writer, out Output, opts options) error {
	if opts.share {
		return writeTextBudget(w, []byte(shareSummary(out, firstShareRun(out))), opts)
	}
	out.Budget = OutputBudget{MaxLines: opts.maxLines, MaxBytes: opts.maxBytes, Omitted: []string{}}
	if !opts.json {
		var buf bytes.Buffer
		if out.Demo {
			fmt.Fprintln(&buf, demoNotice)
		}
		writeBrief(&buf, out.Resolution, out.Evidence)
		for _, run := range out.Attribution {
			// Name the workflow from the run itself; with several failed runs, say
			// which run each attribution line belongs to.
			wf, label := "run", ""
			for _, r := range out.Runs {
				if r.ID == run.RunID {
					wf = firstNonEmpty(safe(r.Workflow), "run")
					if len(out.Attribution) > 1 {
						label = fmt.Sprintf(" (%s #%d)", wf, r.Number)
					}
				}
			}
			for _, job := range run.Jobs {
				fmt.Fprintf(&buf, "  attribution%s: %s [%s] %s: %s\n", label, job.Decision.Class, job.Decision.Strength, safe(job.Job), safe(strings.Join(job.Decision.Reasons, " ")))
				if f := job.Decision.Flaky; f != nil {
					if f.Source == "attempt" {
						fmt.Fprintf(&buf, "    passed on the same commit: attempt %d of this run\n", f.Attempt)
					} else {
						fmt.Fprintf(&buf, "    passed on the same commit: %s #%d (%s)\n", wf, f.RunNumber, safe(f.Event))
					}
				}
				if n := job.Decision.BaseUntestedCommits; n != nil {
					fmt.Fprintf(&buf, "    base commits not verified in scan: %d\n", *n)
				} else if job.Decision.BaseUntestedReason != "" {
					fmt.Fprintf(&buf, "    base unverified count unavailable: %s\n", safe(job.Decision.BaseUntestedReason))
				}
				if r := job.Decision.Range; r != nil && len(r.FilesInEvidence) > 0 {
					fmt.Fprintf(&buf, "    evidence-mentioned changed files (context, not cause): %s\n", safe(strings.Join(r.FilesInEvidence, ", ")))
				}
				if st := job.Decision.Streak; st != nil {
					fmt.Fprintf(&buf, "    observed failure streak: %d run(s), oldest %s #%d; boundary observed: %t\n", st.ObservedFailedRuns, wf, st.OldestRunNumber, st.BoundaryObserved)
				}
				if b := job.Decision.Baseline; b != nil {
					fmt.Fprintf(&buf, "    last comparable base job: %s #%d on %s (%s, %s)\n", wf, b.RunNumber, safe(b.Branch), shortSHA(b.SHA), safe(b.Conclusion))
				}
			}
			for _, l := range run.Limits {
				fmt.Fprintf(&buf, "  attribution limit: %s\n", safe(l))
			}
		}
		for _, l := range out.Limits {
			fmt.Fprintln(&buf, "  limit: "+l)
		}
		return writeTextBudget(w, buf.Bytes(), opts)
	}
	// Work on a deep copy so budgeting never mutates shared engine/TUI evidence.
	encoded, err := json.Marshal(out)
	if err != nil {
		return err
	}
	out = Output{}
	if err = json.Unmarshal(encoded, &out); err != nil {
		return err
	}
	encode := func() ([]byte, error) {
		var b []byte
		var e error
		if out.Budget.Compacted {
			b, e = json.Marshal(out)
		} else {
			b, e = json.MarshalIndent(out, "", "  ")
		}
		return append(b, '\n'), e
	}
	b, err := encode()
	if err != nil {
		return err
	}
	if fits(b, opts) {
		_, err = w.Write(b)
		return err
	}
	out.Budget.Compacted = true
	b, err = encode()
	if err != nil {
		return err
	}
	if fits(b, opts) {
		_, err = w.Write(b)
		return err
	}
	omit := func(path string) { out.Budget.Truncated = true; out.Budget.Omitted = append(out.Budget.Omitted, path) }
	// Drop optional material first; preserve verdict, target and primary text.
	steps := []func(){
		func() {
			for i := range out.Attribution {
				for j := range out.Attribution[i].Jobs {
					r := out.Attribution[i].Jobs[j].Decision.Range
					if r != nil && len(r.Commits) > 0 {
						r.Commits = nil
						r.Complete = false
						omit(fmt.Sprintf("attribution[%d].jobs[%d].decision.range.commits", i, j))
					}
					if r != nil && len(r.Files) > 0 {
						r.Files = nil
						r.FilesComplete = false
						r.FilesInEvidenceComplete = false
						omit(fmt.Sprintf("attribution[%d].jobs[%d].decision.range.files", i, j))
					}
				}
			}
		},
		func() {
			for i := range out.Attribution {
				for j := range out.Attribution[i].Jobs {
					r := out.Attribution[i].Jobs[j].Decision.Range
					if r != nil && len(r.FilesInEvidence) > 0 {
						r.FilesInEvidence = nil
						r.FilesInEvidenceComplete = false
						omit(fmt.Sprintf("attribution[%d].jobs[%d].decision.range.files_in_evidence", i, j))
					}
				}
			}
		},
		func() {
			for i := range out.Evidence {
				ev := &out.Evidence[i].Evidence
				if ev.Primary != nil && len(ev.Primary.Context) > 0 {
					ev.Primary.Context = nil
					omit(fmt.Sprintf("evidence[%d].evidence.primary.context", i))
				}
				if len(ev.Supporting) > 0 {
					ev.Supporting = []model.Candidate{}
					omit(fmt.Sprintf("evidence[%d].evidence.supporting", i))
				}
			}
		},
		func() {
			for i := range out.Evidence {
				ev := &out.Evidence[i].Evidence
				if len(ev.Groups) > 0 {
					ev.Groups = []model.FailureGroup{}
					omit(fmt.Sprintf("evidence[%d].evidence.groups", i))
				}
				if len(ev.ToolHints) > 0 {
					ev.ToolHints = []string{}
					omit(fmt.Sprintf("evidence[%d].evidence.tool_hints", i))
				}
			}
		},
		func() {
			if len(out.UnrelatedRuns) > 0 {
				out.UnrelatedRuns = []model.Run{}
				omit("unrelated_runs")
			}
			if out.MergedPRChecks != nil {
				out.MergedPRChecks = nil
				omit("merged_pr_checks")
			}
			if out.History != nil {
				out.History = nil
				omit("history")
			}
		},
		func() {
			if len(out.Evidence) > 1 {
				out.Evidence = out.Evidence[:1]
				omit("evidence[1:]")
			}
		},
		func() {
			if len(out.Runs) > 0 {
				out.Runs = []model.Run{}
				omit("runs")
			}
		},
	}
	for _, step := range steps {
		step()
		b, err = encode()
		if err != nil {
			return err
		}
		if fits(b, opts) {
			_, err = w.Write(b)
			return err
		}
	}
	// Refuse rather than silently cutting primary evidence or emitting invalid JSON.
	return budgetError()
}

func fits(b []byte, opts options) bool {
	return len(b) <= opts.maxBytes && bytes.Count(b, []byte("\n")) <= opts.maxLines
}
func budgetError() error {
	return &exitError{ExitUsage, fmt.Errorf("output cannot fit the budget without losing required evidence; increase --max-lines/--max-bytes (no output written)")}
}

func writeTextBudget(w io.Writer, b []byte, opts options) error {
	if fits(b, opts) {
		_, err := w.Write(b)
		return err
	}
	// Keep whole lines and make omissions unmistakable. Never split UTF-8.
	marker := []byte("[output truncated; increase --max-lines/--max-bytes]\n")
	if opts.demo {
		marker = []byte("DEMO: synthetic data [output truncated; increase --max-lines/--max-bytes]\n")
	}
	if !fits(marker, opts) {
		return budgetError()
	}
	lines := bytes.SplitAfter(b, []byte("\n"))
	kept := []byte{}
	for _, l := range lines {
		trial := append(append([]byte{}, kept...), l...)
		trial = append(trial, marker...)
		if !fits(trial, opts) {
			break
		}
		kept = append(kept, l...)
	}
	_, err := w.Write(append(kept, marker...))
	return err
}
