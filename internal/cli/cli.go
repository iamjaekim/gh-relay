// Package cli wires the gh relay command line. It only parses input and picks
// a renderer; fetching and evidence selection live in other packages so the
// TUI, text and JSON outputs share one result (PRD P7).
package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/repository"
	"github.com/spf13/cobra"

	"github.com/iamjaekim/gh-relay/internal/attribution"
	"github.com/iamjaekim/gh-relay/internal/buildinfo"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/ghauth"
	"github.com/iamjaekim/gh-relay/internal/gitstate"
	"github.com/iamjaekim/gh-relay/internal/model"
	"github.com/iamjaekim/gh-relay/internal/target"
)

// Exit codes. Lookup failures and CI results are kept apart (PRD 8.1).
const (
	ExitOK        = 0
	ExitError     = 1
	ExitUsage     = 2
	ExitAuth      = 4
	ExitCIFailed  = 10
	ExitCIPending = 11
	ExitCIUnknown = 12
)

// SchemaVersion is the current pre-v1 JSON contract version.
const SchemaVersion = "0.2"

// Deps are the external lookups, replaceable in tests.
type Deps struct {
	CopyText             func(string) error
	TokenLookup          ghauth.TokenLookup
	CurrentRepo          func() (repository.Repository, error)
	Git                  gitstate.Runner
	NewClient            func(host string) (ghapi.Getter, error)
	NewAttributionClient func(host string) (ghapi.Getter, error)
	NewRaw               func(host string) (fetch.Downloader, error)
}

func defaultDeps() Deps {
	return Deps{
		TokenLookup:          ghauth.DefaultLookup,
		CurrentRepo:          repository.Current,
		Git:                  gitstate.ExecRunner,
		NewClient:            func(host string) (ghapi.Getter, error) { return ghapi.New(host) },
		NewAttributionClient: func(host string) (ghapi.Getter, error) { return ghapi.NewCached(host) },
		NewRaw:               func(host string) (fetch.Downloader, error) { return ghapi.NewRaw(host) },
	}
}

type options struct {
	prNumber   int
	share      bool
	demo       bool
	json       bool
	brief      bool
	repo       string
	branch     string
	runID      int64
	version    bool
	maxLines   int
	maxBytes   int
	exitStatus bool
}

// Main runs the CLI and returns the process exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	return run(args, stdout, stderr, defaultDeps())
}

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }

func run(args []string, stdout, stderr io.Writer, deps Deps) int {
	var opts options
	cmd := &cobra.Command{
		Use:           "gh relay",
		Short:         "Show why GitHub Actions failed for the commit you are on",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if opts.demo {
				if cmd.Parent() != nil {
					return &exitError{ExitUsage, errors.New("--demo is for the root command; try gh relay --demo")}
				}
				for _, name := range []string{"repo", "branch", "run", "pr", "exit-status"} {
					if cmd.Flag(name).Changed {
						return &exitError{ExitUsage, fmt.Errorf("--demo cannot be combined with --%s", name)}
					}
				}
			}
			if cmd.Flag("pr").Changed {
				if opts.prNumber <= 0 {
					return &exitError{ExitUsage, errors.New("--pr must be a positive PR number")}
				}
				if cmd.Parent() != nil || cmd.Flag("run").Changed || cmd.Flag("branch").Changed {
					return &exitError{ExitUsage, errors.New("--pr cannot be combined with --run, --branch or a subcommand")}
				}
			}
			if opts.share && cmd.Name() == "logs" {
				return &exitError{ExitUsage, errors.New("--share is not supported by logs")}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if opts.version {
				fmt.Fprintln(stdout, buildinfo.String())
				return nil
			}
			if (opts.json && opts.brief) || (opts.share && (opts.json || opts.brief)) {
				return &exitError{ExitUsage, errors.New("choose only one of --json, --brief and --share")}
			}
			if opts.maxLines < 1 || opts.maxBytes < 1 || opts.runID < 0 {
				return &exitError{ExitUsage, errors.New("output budgets must be positive and run ID must not be negative")}
			}
			if !opts.json && !opts.brief && !opts.share && !opts.exitStatus && isTTY(stdout) {
				return startTUI(opts, stdout, deps)
			}
			stop := startProgress(stderr, !opts.demo && isTTY(stderr), 3*time.Second)
			defer stop()
			return root(opts, stdout, deps)
		},
	}
	cmd.AddCommand(logsCmd(&opts, stdout, deps))
	cmd.AddCommand(explainCmd(&opts, stdout, deps))
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	f := cmd.PersistentFlags()
	f.BoolVar(&opts.demo, "demo", false, "explore synthetic CI evidence offline (no git, login or network)")
	f.BoolVar(&opts.json, "json", false, "print machine-readable JSON (no TUI, no prompts)")
	f.BoolVar(&opts.share, "share", false, "print a reviewable human-shareable summary (never copies automatically)")
	f.BoolVar(&opts.brief, "brief", false, "print a short plain-text summary and exit")
	f.StringVarP(&opts.repo, "repo", "R", "", "repository as [HOST/]OWNER/REPO (default: current git repository)")
	f.StringVarP(&opts.branch, "branch", "b", "", "inspect the latest commit of this remote branch instead of local HEAD")
	f.IntVar(&opts.prNumber, "pr", 0, "inspect exact PR HEAD checks without checking out the branch")
	f.Int64Var(&opts.runID, "run", 0, "inspect this workflow run ID (not the run number)")
	f.IntVar(&opts.maxLines, "max-lines", 200, "maximum serialized output lines")
	f.IntVar(&opts.maxBytes, "max-bytes", 65536, "maximum serialized output bytes (UTF-8)")
	f.BoolVar(&opts.exitStatus, "exit-status", false, "exit 10 for failed CI, 11 pending, 12 unknown; lookup errors stay distinct")
	f.BoolVar(&opts.version, "version", false, "print version information")

	if err := cmd.Execute(); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			if ee.err != nil {
				fmt.Fprintln(stderr, "relay: "+ee.Error())
			}
			return ee.code
		}
		fmt.Fprintln(stderr, "relay: "+err.Error())
		return ExitUsage
	}
	return ExitOK
}

// Output is the JSON document for the root command.
type Output struct {
	SchemaVersion string `json:"schema_version"`
	Demo          bool   `json:"demo,omitempty"`
	model.Resolution
	Evidence    []model.RunEvidence     `json:"evidence"`
	Limits      []string                `json:"limits"`
	Budget      OutputBudget            `json:"budget"`
	Attribution []attribution.RunResult `json:"attribution,omitempty"`
}

func root(opts options, stdout io.Writer, deps Deps) error {
	if (opts.json && opts.brief) || (opts.share && (opts.json || opts.brief)) {
		return &exitError{ExitUsage, errors.New("choose only one of --json, --brief and --share")}
	}
	if opts.maxLines < 1 || opts.maxBytes < 1 {
		return &exitError{ExitUsage, errors.New("output budgets must be positive")}
	}
	if opts.runID < 0 {
		return &exitError{ExitUsage, errors.New("--run must be a positive run ID")}
	}
	out, err := collectOutput(opts, deps)
	if err != nil {
		return err
	}
	res := out.Resolution
	// This runs only for noninteractive output. TUI still renders existing evidence
	// without waiting; asynchronous TUI integration is a separate task.
	if !opts.demo && !opts.share && len(out.Evidence) > 0 {
		newAttrClient := deps.NewAttributionClient
		if newAttrClient == nil {
			newAttrClient = deps.NewClient
		}
		api, apiErr := newAttrClient(res.Target.Host)
		raw, rawErr := deps.NewRaw(res.Target.Host)
		if rawErr != nil {
			out.Limits = append(out.Limits, "Attribution signature comparison unavailable: log client initialization failed.")
		}
		if apiErr != nil {
			out.Limits = append(out.Limits, "Attribution unavailable: API client initialization failed.")
		} else {
			for _, re := range out.Evidence {
				for _, r := range res.Runs {
					if r.ID == re.RunID {
						out.Attribution = append(out.Attribution, attribution.Lookup(api, res.Target, r, re.Jobs, re.Evidence, raw))
						break
					}
				}
			}
		}
	}
	if err := writeOutput(stdout, out, opts); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			return err
		}
		return &exitError{ExitError, err}
	}
	if opts.exitStatus {
		if code := ciExitCode(res.Verdict); code != ExitOK {
			return &exitError{code: code}
		}
	}
	return nil
}

// collectOutput is the shared read-only engine for all renderers.
func collectOutput(opts options, deps Deps) (Output, error) {
	if opts.demo {
		return demoSnapshot().data.out, nil
	}
	res, client, err := resolveOutput(opts, deps)
	if err != nil {
		return Output{}, err
	}
	repo := res.Target
	evs := []model.RunEvidence{}
	if res.Verdict == model.VerdictFailed {
		raw, err := deps.NewRaw(repo.Host)
		if err != nil {
			return Output{}, &exitError{ExitError, err}
		}
		evs = analyzeFailures(&fetch.Fetcher{API: client, Raw: raw, Owner: repo.Owner, Repo: repo.Repo, Parallelism: 4}, res.Runs)
	}
	out := Output{SchemaVersion: SchemaVersion, Resolution: res, Evidence: evs, Limits: []string{}}
	failedRuns := 0
	for _, r := range res.Runs {
		if r.Status == "completed" && (r.Conclusion == "failure" || r.Conclusion == "timed_out" || r.Conclusion == "startup_failure") {
			failedRuns++
		}
	}
	if failedRuns > len(evs) {
		out.Limits = append(out.Limits, fmt.Sprintf("analyzed %d of %d failed runs (API safety cap)", len(evs), failedRuns))
	}
	return out, nil
}

func resolveRepo(flag string, deps Deps) (repository.Repository, model.LocalState, bool, error) {
	current, curErr := deps.CurrentRepo()
	var local model.LocalState
	if curErr == nil {
		local = gitstate.Read(deps.Git)
	}
	if flag != "" {
		r, err := repository.Parse(flag)
		if err != nil {
			return r, local, false, fmt.Errorf("invalid --repo %q: %w", flag, err)
		}
		matches := curErr == nil && strings.EqualFold(r.Host, current.Host) &&
			strings.EqualFold(r.Owner, current.Owner) && strings.EqualFold(r.Name, current.Name)
		return r, local, matches, nil
	}
	if curErr != nil {
		return current, local, false, errors.New("not in a GitHub repository: run inside a clone or pass --repo OWNER/REPO")
	}
	return current, local, true, nil
}

// resolveOutput intentionally does not download logs. The TUI can load one
// selected run before spending time on other failures.
func resolveOutput(opts options, deps Deps) (model.Resolution, ghapi.Getter, error) {
	repo, local, matches, err := resolveRepo(opts.repo, deps)
	if err != nil {
		return model.Resolution{}, nil, &exitError{ExitUsage, err}
	}
	if _, err := ghauth.Check(repo.Host, deps.TokenLookup); err != nil {
		return model.Resolution{}, nil, &exitError{ExitAuth, err}
	}
	client, err := deps.NewClient(repo.Host)
	if err != nil {
		return model.Resolution{}, nil, &exitError{ExitError, err}
	}
	res, err := target.Resolve(target.Input{
		Host: repo.Host, Owner: repo.Owner, Repo: repo.Name,
		RunID: opts.runID, PRNumber: opts.prNumber, Branch: opts.branch, Local: local, LocalMatches: matches,
	}, client)
	if err != nil {
		return model.Resolution{}, nil, &exitError{ExitError, err}
	}
	return res, client, nil
}
