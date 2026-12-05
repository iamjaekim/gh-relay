// Package target decides which commit and workflow runs Relay inspects
// (PRD Section 6). It prefers the exact local HEAD commit and never
// substitutes an older run as the current result.
package target

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/gitstate"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// Input is everything target selection needs besides the API.
type Input struct {
	Host, Owner, Repo string
	PRNumber          int
	RunID             int64  // explicit run wins
	Branch            string // explicit branch
	Local             model.LocalState
	// LocalMatches is true when the local working copy is a clone of Owner/Repo.
	LocalMatches bool
	now          func() time.Time // defaults to time.Now
}

type apiRun struct {
	ID         int64 `json:"id"`
	WorkflowID int64 `json:"workflow_id"`
	Repository struct {
		ID int64 `json:"id"`
	} `json:"repository"`
	PullRequests []struct {
		Number int `json:"number"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			SHA  string `json:"sha"`
			Ref  string `json:"ref"`
			Repo struct {
				Name  string `json:"name"`
				Owner struct {
					Login string `json:"login"`
				} `json:"owner"`
				ID       int64  `json:"id"`
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"base"`
	} `json:"pull_requests"`
	Name       string    `json:"name"`
	RunNumber  int       `json:"run_number"`
	RunAttempt int       `json:"run_attempt"`
	Event      string    `json:"event"`
	Status     string    `json:"status"`
	Conclusion *string   `json:"conclusion"`
	HeadSHA    string    `json:"head_sha"`
	HeadBranch string    `json:"head_branch"`
	HTMLURL    string    `json:"html_url"`
	CreatedAt  time.Time `json:"created_at"`
}

func (r apiRun) model() model.Run {
	c := ""
	if r.Conclusion != nil {
		c = *r.Conclusion
	}
	out := model.Run{ID: r.ID, WorkflowID: r.WorkflowID, Number: r.RunNumber, Attempt: r.RunAttempt, Workflow: r.Name, Event: r.Event,
		Status: r.Status, Conclusion: c, HeadSHA: r.HeadSHA, HeadBranch: r.HeadBranch, URL: r.HTMLURL, CreatedAt: r.CreatedAt}
	if len(r.PullRequests) == 1 && strings.EqualFold(r.PullRequests[0].Head.SHA, r.HeadSHA) {
		pr := r.PullRequests[0]
		out.PRBaseSHA = pr.Base.SHA
		out.PRBaseRef = pr.Base.Ref
		out.PRBaseRepo = pr.Base.Repo.FullName
		out.PRBaseRepoSame = r.Repository.ID != 0 && pr.Base.Repo.ID != 0 && r.Repository.ID == pr.Base.Repo.ID
		if out.PRBaseRepo == "" && pr.Base.Repo.Owner.Login != "" && pr.Base.Repo.Name != "" {
			out.PRBaseRepo = pr.Base.Repo.Owner.Login + "/" + pr.Base.Repo.Name
		}
	}
	return out
}

type runsResp struct {
	WorkflowRuns []apiRun `json:"workflow_runs"`
}

// Resolve picks the target SHA and collects its runs and other checks.
func Resolve(in Input, api ghapi.Getter) (model.Resolution, error) {
	res := model.Resolution{Runs: []model.Run{}, UnrelatedRuns: []model.Run{}, OtherChecks: []model.Check{}, Notes: []string{}}
	t := model.Target{Host: in.Host, Owner: in.Owner, Repo: in.Repo}
	if in.LocalMatches {
		t.Local = in.Local
	}
	repoPath := "repos/" + in.Owner + "/" + in.Repo
	var commit commitInfo
	var selectedPR *pullRequest

	switch {
	case in.PRNumber > 0:
		var err error
		selectedPR, err = getPR(api, repoPath, in.PRNumber)
		if err != nil {
			return res, err
		}
		t.SHA, t.Branch, t.Source = selectedPR.Head.SHA, selectedPR.Head.Ref, "pull_request_head"
		t.PRNumber = in.PRNumber
		t.Local = model.LocalState{}
		res.Notes = append(res.Notes, fmt.Sprintf("PR #%d: inspecting exact HEAD %s in %s/%s. Synthetic merge and pull_request_target runs are not counted.", in.PRNumber, short(t.SHA), in.Owner, in.Repo))
		if selectedPR.Head.Repo == nil {
			res.Notes = append(res.Notes, "The PR head repository is deleted or unavailable; only checks already attached to this exact HEAD in the base repository can be inspected.")
		} else if !strings.EqualFold(selectedPR.Head.Repo.FullName, in.Owner+"/"+in.Repo) {
			res.Notes = append(res.Notes, "Fork PR: only base-repository Actions runs for the exact PR HEAD are counted; source-fork push runs are not included.")
		}
	case in.RunID != 0:
		var r apiRun
		if err := api.Get(fmt.Sprintf("%s/actions/runs/%d", repoPath, in.RunID), &r); err != nil {
			return res, fmt.Errorf("run %d: %w", in.RunID, err)
		}
		t.SHA, t.Branch, t.Source = r.HeadSHA, r.HeadBranch, "run_id"
		res.Target = t
		res.Runs = []model.Run{r.model()}
		res.Verdict = Verdict(res.Runs)
		res.OtherChecks, res.Notes = otherChecks(api, repoPath, t.SHA, res.Notes)
		return res, nil
	case in.Branch != "":
		c, err := getCommit(api, repoPath, in.Branch)
		if err != nil {
			return res, err
		}
		commit = c
		t.SHA, t.Branch, t.Source = c.SHA, in.Branch, "branch"
	case in.LocalMatches && in.Local.InRepo && in.Local.HeadSHA != "":
		t.SHA, t.Branch, t.Source = in.Local.HeadSHA, in.Local.Branch, "local_head"
	default:
		var repo struct {
			DefaultBranch string `json:"default_branch"`
		}
		if err := api.Get(repoPath, &repo); err != nil {
			return res, fmt.Errorf("repository %s/%s: %w", in.Owner, in.Repo, err)
		}
		c, err := getCommit(api, repoPath, repo.DefaultBranch)
		if err != nil {
			return res, err
		}
		commit = c
		t.SHA, t.Branch, t.Source = c.SHA, repo.DefaultBranch, "default_branch"
	}
	res.Target = t

	if t.Source == "local_head" {
		if t.Local.Dirty {
			res.Notes = append(res.Notes, "Uncommitted local changes are not part of what CI checked.")
		}
		if t.Local.Detached {
			res.Notes = append(res.Notes, "Detached HEAD: matching runs by commit SHA only.")
		}
	}

	var runs runsResp
	if err := api.Get(fmt.Sprintf("%s/actions/runs?head_sha=%s&per_page=100", repoPath, t.SHA), &runs); err != nil {
		return res, fmt.Errorf("workflow runs for %s: %w", short(t.SHA), err)
	}
	for _, r := range runs.WorkflowRuns {
		if r.HeadSHA != t.SHA {
			continue
		}
		if CommitEvent(r.Event) && (selectedPR == nil || prRunMatches(r, selectedPR)) {
			mr := r.model()
			if selectedPR != nil && r.Event == "pull_request" {
				mr.PRBaseSHA = selectedPR.Base.SHA
				mr.PRBaseRef = selectedPR.Base.Ref
				mr.PRBaseRepo = selectedPR.Base.Repo.FullName
				mr.PRBaseRepoSame = strings.EqualFold(mr.PRBaseRepo, in.Owner+"/"+in.Repo)
			}
			res.Runs = append(res.Runs, mr)
		} else {
			res.UnrelatedRuns = append(res.UnrelatedRuns, r.model())
		}
	}
	sort.SliceStable(res.Runs, func(i, j int) bool { return res.Runs[i].CreatedAt.After(res.Runs[j].CreatedAt) })
	if n := len(res.UnrelatedRuns); n > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("%d run(s) from other triggers (%s) are not counted in the verdict.", n, strings.Join(eventsOf(res.UnrelatedRuns), ", ")))
	}
	res.Verdict = Verdict(res.Runs)

	if selectedPR != nil {
		if len(res.Runs) == 0 {
			res.Notes = append(res.Notes, "No matching Actions run for this PR HEAD in the base repository. GitHub may show checks for a synthetic merge commit instead; Relay does not substitute those or older runs.")
		}
		if len(runs.WorkflowRuns) >= 100 {
			if res.Verdict == model.VerdictPassed {
				res.Verdict = model.VerdictUnknown
			}
			res.Notes = append(res.Notes, "PR-head run listing reached the 100-run safety cap; some workflows may be omitted.")
		}
		res.OtherChecks, res.Notes = otherChecks(api, repoPath, t.SHA, res.Notes)
		return res, nil
	}
	if len(res.Runs) == 0 {
		if t.Source == "local_head" && !t.Local.SkipCI && !t.Local.Unpushed {
			commit, _ = getCommit(api, repoPath, t.SHA)
		}
		now := in.now
		if now == nil {
			now = time.Now
		}
		if (t.Source == "local_head" && t.Local.SkipCI) || (t.Source != "local_head" && gitstate.HasSkipMarker(commit.Commit.Message)) {
			res.Notes = append(res.Notes, fmt.Sprintf("HEAD %s asks CI to skip it ([skip ci]), so no run is expected.", short(t.SHA)))
		} else if t.Source == "local_head" && t.Local.Unpushed {
			res.Notes = append(res.Notes, fmt.Sprintf("HEAD %s is not pushed, so CI has not seen it.", short(t.SHA)))
		} else if age := now().Sub(commit.Commit.Committer.Date); !commit.Commit.Committer.Date.IsZero() && age >= 0 && age < 3*time.Minute {
			res.NoRunGrace = true
			res.Notes = append(res.Notes, fmt.Sprintf("No workflow run for %s yet.", short(t.SHA)))
		} else {
			res.Notes = append(res.Notes, "No workflow ran for this commit.")
		}
		res.MergedPRChecks = mergedPRChecks(api, repoPath, t.SHA)
		if t.Branch != "" {
			var hist runsResp
			if err := api.Get(fmt.Sprintf("%s/actions/runs?branch=%s&per_page=20", repoPath, url.QueryEscape(t.Branch)), &hist); err == nil {
				hasPush := false
				for _, r := range hist.WorkflowRuns {
					hasPush = hasPush || r.Event == "push"
				}
				if !hasPush && !res.NoRunGrace && repoHasWorkflows(api, repoPath) {
					res.Notes = append(res.Notes, "This repository has Actions workflows, but no push-triggered runs were found in this branch’s recent run history.")
				}
				// Prefer a real workflow over Dependabot's dependency-graph runs.
				for _, r := range hist.WorkflowRuns {
					if r.Event != "dynamic" {
						h := r.model()
						res.History = &h
						break
					}
				}
			}
		}
	}
	res.OtherChecks, res.Notes = otherChecks(api, repoPath, t.SHA, res.Notes)
	return res, nil
}

// commitEvents are triggers that test the commit itself. Scheduled jobs,
// comment bots and dependency-graph runs also report the default branch SHA
// but say nothing about the change.
var commitEvents = map[string]bool{
	"push": true, "pull_request": true, "pull_request_target": true,
	"merge_group": true, "workflow_dispatch": true, "workflow_run": true,
}

// CommitEvent reports whether a run event counts toward the commit verdict.
func CommitEvent(e string) bool { return commitEvents[e] }

func eventsOf(runs []model.Run) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, r := range runs {
		if !seen[r.Event] {
			seen[r.Event] = true
			out = append(out, r.Event)
		}
	}
	sort.Strings(out)
	return out
}

type commitInfo struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message   string `json:"message"`
		Committer struct {
			Date time.Time `json:"date"`
		} `json:"committer"`
	} `json:"commit"`
}

func getCommit(api ghapi.Getter, repoPath, ref string) (commitInfo, error) {
	var c commitInfo
	if err := api.Get(repoPath+"/commits/"+url.PathEscape(ref), &c); err != nil {
		return commitInfo{}, fmt.Errorf("commit for %q: %w", ref, err)
	}
	return c, nil
}

func repoHasWorkflows(api ghapi.Getter, repoPath string) bool {
	var workflows struct {
		Count int `json:"total_count"`
	}
	return api.Get(repoPath+"/actions/workflows?per_page=1", &workflows) == nil && workflows.Count > 0
}

var failing = map[string]bool{"failure": true, "timed_out": true, "startup_failure": true}

// Verdict summarizes runs at the commit level. A completed failure wins over
// runs that are still going, so the first screen can show it immediately.
func Verdict(runs []model.Run) model.Verdict {
	if len(runs) == 0 {
		return model.VerdictNoRun
	}
	var running, approval, unknown bool
	for _, r := range runs {
		switch {
		case r.Status != "completed":
			running = true
		case failing[r.Conclusion]:
			return model.VerdictFailed
		case r.Conclusion == "action_required":
			approval = true
		case r.Conclusion == "success" || r.Conclusion == "skipped" || r.Conclusion == "neutral":
		default: // cancelled, stale, empty
			unknown = true
		}
	}
	switch {
	case running:
		return model.VerdictRunning
	case approval:
		return model.VerdictNeedsApproval
	case unknown:
		return model.VerdictUnknown
	}
	return model.VerdictPassed
}

func otherChecks(api ghapi.Getter, repoPath, sha string, notes []string) ([]model.Check, []string) {
	checks, checkErr, _ := readChecks(api, repoPath, sha, false)
	if checkErr != nil {
		notes = append(notes, "Other checks unavailable: "+checkErr.Error())
	}
	return checks, notes
}

func readChecks(api ghapi.Getter, repoPath, sha string, includeActions bool) ([]model.Check, error, error) {
	checks := []model.Check{}
	var cr struct {
		CheckRuns []struct {
			Name       string  `json:"name"`
			Status     string  `json:"status"`
			Conclusion *string `json:"conclusion"`
			HTMLURL    string  `json:"html_url"`
			App        struct {
				Slug string `json:"slug"`
			} `json:"app"`
		} `json:"check_runs"`
	}
	checkErr := api.Get(fmt.Sprintf("%s/commits/%s/check-runs?per_page=100", repoPath, sha), &cr)
	if checkErr == nil {
		for _, c := range cr.CheckRuns {
			if !includeActions && c.App.Slug == "github-actions" {
				continue
			}
			state := "pending"
			if c.Status == "completed" && c.Conclusion != nil {
				state = normalizeConclusion(*c.Conclusion)
			}
			checks = append(checks, model.Check{Name: c.Name, Source: "check_run", App: c.App.Slug, State: state, URL: c.HTMLURL})
		}
	}
	var st struct {
		Statuses []struct {
			Context   string `json:"context"`
			State     string `json:"state"`
			TargetURL string `json:"target_url"`
		} `json:"statuses"`
	}
	statusErr := api.Get(fmt.Sprintf("%s/commits/%s/status", repoPath, sha), &st)
	if statusErr == nil {
		for _, s := range st.Statuses {
			checks = append(checks, model.Check{Name: s.Context, Source: "status", State: s.State, URL: s.TargetURL})
		}
	}
	return checks, checkErr, statusErr
}

func normalizeConclusion(c string) string {
	switch c {
	case "success", "neutral", "skipped":
		return c
	case "failure", "timed_out", "startup_failure", "action_required":
		return "failure"
	default:
		return c
	}
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
