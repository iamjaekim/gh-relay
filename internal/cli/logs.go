package cli

import (
	"bytes"
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghauth"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func logsCmd(opts *options, stdout io.Writer, deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "logs <run-id>",
		Short: "Print the failed-step logs of a run with their source",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.json || opts.brief || opts.exitStatus {
				return &exitError{ExitUsage, fmt.Errorf("logs emits raw text; use explain <run-id> --json for structured evidence")}
			}
			if opts.maxLines < 1 || opts.maxBytes < 1 {
				return &exitError{ExitUsage, fmt.Errorf("output budgets must be positive")}
			}
			id, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil || id <= 0 {
				return &exitError{ExitUsage, fmt.Errorf("run id must be a number (the run ID, not the run number): %q", args[0])}
			}
			repo, _, _, err := resolveRepo(opts.repo, deps)
			if err != nil {
				return &exitError{ExitUsage, err}
			}
			if _, err := ghauth.Check(repo.Host, deps.TokenLookup); err != nil {
				return &exitError{ExitAuth, err}
			}
			client, err := deps.NewClient(repo.Host)
			if err != nil {
				return &exitError{ExitError, err}
			}
			raw, err := deps.NewRaw(repo.Host)
			if err != nil {
				return &exitError{ExitError, err}
			}
			var run struct {
				ID      int64 `json:"id"`
				Attempt int   `json:"run_attempt"`
			}
			if err := client.Get(fmt.Sprintf("repos/%s/%s/actions/runs/%d", repo.Owner, repo.Name, id), &run); err != nil {
				return &exitError{ExitError, fmt.Errorf("run %d: %w", id, err)}
			}
			f := &fetch.Fetcher{API: client, Raw: raw, Owner: repo.Owner, Repo: repo.Name}
			data, err := f.Collect(model.Run{ID: run.ID, Attempt: run.Attempt})
			if err != nil {
				return &exitError{ExitError, err}
			}
			var buf bytes.Buffer
			writeLogs(&buf, data)
			return writeTextBudget(stdout, buf.Bytes(), *opts)
		},
	}
}

func writeLogs(w io.Writer, d model.RunData) {
	names := map[int64]model.Job{}
	for _, j := range d.Jobs {
		names[j.ID] = j
	}
	label := func(jobID int64, step int) string {
		j := names[jobID]
		if step == 0 {
			return j.Name
		}
		for _, s := range j.Steps {
			if s.Number == step {
				return fmt.Sprintf("%s › %s (step %d)", j.Name, s.Name, step)
			}
		}
		return fmt.Sprintf("%s › step %d", j.Name, step)
	}
	if len(d.Logs) == 0 && len(d.Gaps) == 0 {
		fmt.Fprintln(w, "No failed steps in this run.")
	}
	for _, lg := range d.Logs {
		complete := ""
		if !lg.Complete {
			complete = ", partial"
		}
		fmt.Fprintf(w, "==> %s [%s log, %d lines%s]\n", label(lg.JobID, lg.Step), lg.Source, len(lg.Lines), complete)
		if lg.Note != "" {
			fmt.Fprintf(w, "    note: %s\n", lg.Note)
		}
		for _, l := range lg.Lines {
			fmt.Fprintln(w, l)
		}
	}
	for _, g := range d.Gaps {
		fmt.Fprintf(w, "==> %s [log unavailable: %s]\n", label(g.JobID, g.Step), g.Reason)
	}
}
