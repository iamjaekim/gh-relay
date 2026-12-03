package attribution

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

type JobResult struct {
	Job      string   `json:"job"`
	Decision Decision `json:"decision"`
}
type RunResult struct {
	RunID   int64       `json:"run_id"`
	Summary Decision    `json:"summary"`
	Jobs    []JobResult `json:"jobs"`
	Limits  []string    `json:"limits"`
}

type limitedAPI struct {
	api ghapi.Getter
	n   int
	max int // 0 means the base-attribution budget of 6
}

func (a *limitedAPI) get(p string, v any) error {
	limit := a.max
	if limit == 0 {
		limit = 6
	}
	if a.n >= limit {
		return fmt.Errorf("attribution request budget exhausted")
	}
	a.n++
	return a.api.Get(p, v)
}

// Lookup deliberately treats unknown or stale base identity as UNKNOWN. It uses
// at most six extra GitHub requests including an optional base-step log, and never executes content.
func Lookup(api ghapi.Getter, target model.Target, run model.Run, jobs []model.Job, ev model.Evidence, raw fetch.Downloader) (out RunResult) {
	out = RunResult{RunID: run.ID, Jobs: []JobResult{}, Limits: []string{}}
	var flaky map[string]flakyHit
	defer func() { applyFlaky(&out, flaky); sanitizeResult(&out); out.Summary = rollup(out.Jobs) }()
	skip := map[string]bool{}
	for _, d := range ev.Demoted {
		skip[d.Job] = true
	}
	for _, j := range jobs {
		if j.Failed() && !skip[j.Name] {
			out.Jobs = append(out.Jobs, JobResult{Job: j.Name, Decision: Decide(nil, "", false)})
		}
	}
	if len(out.Jobs) == 0 {
		out.Limits = append(out.Limits, "No eligible failed jobs were available; no attribution was determined.")
		return out
	}
	repo := fmt.Sprintf("repos/%s/%s", target.Owner, target.Repo)
	names := make([]string, 0, len(out.Jobs))
	for _, j := range out.Jobs {
		names = append(names, j.Job)
	}
	var flakyLimits []string
	flaky, flakyLimits = detectFlaky(api, repo, run, names)
	out.Limits = append(out.Limits, flakyLimits...)
	a := limitedAPI{api: api}
	if run.WorkflowID == 0 {
		out.Limits = append(out.Limits, "Workflow identity is unavailable.")
		return out
	}
	var prs []struct {
		State string `json:"state"`
		Head  struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref  string `json:"ref"`
			SHA  string `json:"sha"`
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"base"`
	}
	var baseRef, baseSHA string
	baseRepo := target.Owner + "/" + target.Repo
	prErr := a.get(repo+"/commits/"+url.PathEscape(run.HeadSHA)+"/pulls?per_page=100", &prs)
	matched := 0
	for _, p := range prs {
		if strings.EqualFold(p.Head.SHA, run.HeadSHA) && p.State == "open" {
			matched++
			baseRef = p.Base.Ref
			baseSHA = p.Base.SHA
			if p.Base.Repo.FullName != "" {
				baseRepo = p.Base.Repo.FullName
			}
		}
	}
	if matched > 1 {
		out.Limits = append(out.Limits, "More than one open PR matched; base is ambiguous.")
		return out
	}
	// A PR can be retargeted or its base can advance after this run. The current
	// pull response is not proof of the base commit that this run actually saw.
	if matched == 1 && (run.PRBaseSHA == "" || !strings.EqualFold(run.PRBaseSHA, baseSHA) || run.PRBaseRef != baseRef || !(strings.EqualFold(run.PRBaseRepo, baseRepo) || (run.PRBaseRepoSame && strings.EqualFold(baseRepo, target.Owner+"/"+target.Repo)))) {
		baseSHA = ""
		out.Limits = append(out.Limits, "Run-specific PR base is unavailable or no longer matches the current PR; history is context only.")
	}
	if matched == 0 {
		var meta struct {
			DefaultBranch string `json:"default_branch"`
		}
		if err := a.get(repo, &meta); err != nil || meta.DefaultBranch == "" {
			out.Limits = append(out.Limits, "Base branch could not be resolved.")
			return out
		}
		baseRef = meta.DefaultBranch
		// An absent, closed or inaccessible PR is not evidence of its historical base.
		if prErr != nil {
			out.Limits = append(out.Limits, "PR lookup unavailable; base commit is not verified.")
		}
		if run.Event == "pull_request" || run.Event == "pull_request_target" {
			out.Limits = append(out.Limits, "PR base commit could not be verified; historical main runs are context only.")
		}
		// For non-PR targets, the current default branch is useful history but not
		// necessarily the base of this historical run. Do not invent a base SHA.
	}
	onBase := matched == 0 && run.Event == "push" && strings.EqualFold(run.HeadBranch, baseRef) && baseRef != ""
	if onBase {
		for i := range out.Jobs {
			out.Jobs[i].Decision.Streak = &RedStreak{ObservedFailedRuns: 1, OldestRunID: run.ID, OldestRunNumber: run.Number, OldestSHA: run.HeadSHA}
		}
	}
	if !strings.EqualFold(baseRepo, target.Owner+"/"+target.Repo) {
		out.Limits = append(out.Limits, "Fork PR workflow identity cannot be safely matched across repositories.")
		return out
	}
	var history struct {
		WorkflowRuns []struct {
			ID      int64     `json:"id"`
			Number  int       `json:"run_number"`
			Attempt int       `json:"run_attempt"`
			HeadSHA string    `json:"head_sha"`
			Created time.Time `json:"created_at"`
			Event   string    `json:"event"`
			Status  string    `json:"status"`
		} `json:"workflow_runs"`
	}
	p := fmt.Sprintf("%s/actions/workflows/%d/runs?branch=%s&event=push&status=completed&per_page=20", repo, run.WorkflowID, url.QueryEscape(baseRef))
	if err := a.get(p, &history); err != nil {
		out.Limits = append(out.Limits, "Base workflow history unavailable.")
		return out
	}
	found := map[string]bool{}
	verified := map[string]map[string]bool{}
	baseJobs := map[string]model.Job{}
	for _, h := range history.WorkflowRuns {
		if h.Status != "completed" || h.Event != "push" || h.ID == run.ID || (!run.CreatedAt.IsZero() && !h.Created.Before(run.CreatedAt)) {
			continue
		}
		var response struct {
			Total int `json:"total_count"`
			Jobs  []struct {
				ID         int64        `json:"id"`
				Name       string       `json:"name"`
				Steps      []model.Step `json:"steps"`
				Status     string       `json:"status"`
				Conclusion string       `json:"conclusion"`
			} `json:"jobs"`
		}
		attempt := h.Attempt
		if attempt < 1 {
			attempt = 1
		}
		p = fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100&page=1", repo, h.ID, attempt)
		if err := a.get(p, &response); err != nil {
			out.Limits = append(out.Limits, "Baseline scan incomplete: request limit or jobs unavailable.")
			break
		}
		if response.Total > len(response.Jobs) {
			out.Limits = append(out.Limits, "Baseline has more than 100 jobs; ambiguous or incomplete match.")
			break
		}
		for i := range out.Jobs {
			if found[out.Jobs[i].Job] {
				continue
			}
			matches := 0
			conclusion := ""
			var baseJob model.Job
			for _, j := range response.Jobs {
				if j.Name == out.Jobs[i].Job && j.Status == "completed" {
					matches++
					conclusion = j.Conclusion
					baseJob = model.Job{ID: j.ID, Name: j.Name, Status: j.Status, Conclusion: j.Conclusion, Steps: j.Steps}
				}
			}
			if matches == 1 && (conclusion == "success" || conclusion == "failure" || conclusion == "timed_out") && h.HeadSHA != "" {
				if verified[out.Jobs[i].Job] == nil {
					verified[out.Jobs[i].Job] = map[string]bool{}
				}
				verified[out.Jobs[i].Job][strings.ToLower(h.HeadSHA)] = true
			}
			if matches > 1 {
				out.Limits = append(out.Limits, "More than one matching job; baseline is ambiguous.")
				found[out.Jobs[i].Job] = true
				continue
			}
			if onBase && matches == 1 && (conclusion == "failure" || conclusion == "timed_out") {
				st := out.Jobs[i].Decision.Streak
				st.ObservedFailedRuns++
				st.OldestRunID = h.ID
				st.OldestRunNumber = h.Number
				st.OldestSHA = h.HeadSHA
				continue
			}
			if onBase && matches == 1 && conclusion == "success" {
				out.Jobs[i].Decision.Streak.BoundaryObserved = true
			}
			if matches == 1 && (conclusion == "success" || conclusion == "failure" || conclusion == "timed_out") {
				b := &Baseline{RunID: h.ID, RunNumber: h.Number, SHA: h.HeadSHA, Branch: baseRef, Job: out.Jobs[i].Job, Conclusion: conclusion}
				st := out.Jobs[i].Decision.Streak
				out.Jobs[i].Decision = Decide(b, baseSHA, false)
				out.Jobs[i].Decision.Streak = st
				baseJobs[out.Jobs[i].Job] = baseJob
				found[out.Jobs[i].Job] = true
			}
		}
		if len(found) == len(out.Jobs) {
			break
		}
	}
	for _, j := range out.Jobs {
		if j.Decision.Baseline == nil {
			out.Limits = append(out.Limits, "No comparable executed job found in the bounded base history.")
			break
		}
	}
	if onBase {
		for _, j := range out.Jobs {
			if j.Decision.Streak != nil && !j.Decision.Streak.BoundaryObserved {
				out.Limits = append(out.Limits, "Red streak boundary not observed within the bounded history scan.")
				break
			}
		}
	}
	// One shared comparison for the first usable baseline. If other jobs have a
	// different baseline they stay UNKNOWN until independently verified.
	var selected *Baseline
	for _, j := range out.Jobs {
		if j.Decision.Baseline != nil {
			selected = j.Decision.Baseline
			break
		}
	}
	if selected != nil && selected.SHA != "" && run.HeadSHA != "" {
		var comparison struct {
			Status    string `json:"status"`
			Ahead     int    `json:"ahead_by"`
			Behind    int    `json:"behind_by"`
			Total     int    `json:"total_commits"`
			MergeBase struct {
				SHA string `json:"sha"`
			} `json:"merge_base_commit"`
			Files []struct {
				Filename string `json:"filename"`
			} `json:"files"`
			Commits []struct {
				SHA    string `json:"sha"`
				Commit struct {
					Message string `json:"message"`
					Author  struct {
						Name string `json:"name"`
					} `json:"author"`
				} `json:"commit"`
			} `json:"commits"`
		}
		path := fmt.Sprintf("%s/compare/%s...%s", repo, url.PathEscape(selected.SHA), url.PathEscape(run.HeadSHA))
		if err := a.get(path, &comparison); err != nil {
			out.Limits = append(out.Limits, "Commit comparison unavailable or request budget reached.")
		} else {
			cr := &CompareRange{BaseSHA: selected.SHA, HeadSHA: run.HeadSHA, Status: comparison.Status, Ahead: comparison.Ahead, Behind: comparison.Behind, Commits: []Commit{}, Complete: comparison.Total == len(comparison.Commits), FilesComplete: comparison.Files != nil && len(comparison.Files) < 300}
			for _, c := range comparison.Commits {
				subject := strings.SplitN(c.Commit.Message, "\n", 2)[0]
				cr.Commits = append(cr.Commits, Commit{SHA: c.SHA, Subject: subject, Author: c.Commit.Author.Name})
			}
			for _, f := range comparison.Files {
				cr.Files = append(cr.Files, f.Filename)
			}
			if !cr.FilesComplete {
				out.Limits = append(out.Limits, "Changed file listing is unavailable or may be truncated.")
			}
			for i := range out.Jobs {
				d := &out.Jobs[i].Decision
				if d.Baseline != nil && strings.EqualFold(d.Baseline.SHA, selected.SHA) {
					jobRange := *cr
					jobRange.FilesInEvidence = evidenceFiles(out.Jobs[i].Job, ev, cr.Files, cr.FilesComplete)
					jobRange.FilesInEvidenceComplete = cr.FilesComplete && ev.Coverage == "full"
					d.Range = &jobRange
				}
			}
			if !cr.Complete {
				out.Limits = append(out.Limits, "Commit range is truncated or incomplete.")
			}
			// A verified passing base is insufficient if it is not an ancestor of the
			// tested head, or if GitHub did not return merge-base identity.
			if !strings.EqualFold(comparison.MergeBase.SHA, selected.SHA) || !(comparison.Status == "ahead" || comparison.Status == "identical") {
				for i := range out.Jobs {
					d := &out.Jobs[i].Decision
					if d.Class == New {
						d.Class = Unknown
						d.Strength = "unknown"
						d.Reasons = []string{"The baseline is not verified as an ancestor of the inspected commit."}
					}
				}
			}
		}
	}
	// NEW requires an ancestry check; a missing comparison cannot be treated as proof.
	for i := range out.Jobs {
		d := &out.Jobs[i].Decision
		if d.Class == New && d.Range == nil {
			d.Class = Unknown
			d.Strength = "unknown"
			d.Reasons = []string{"Base-to-head ancestry could not be verified."}
		}
	}
	// Signature comparison is optional and capped to one step log. Only the
	// current run's primary, strong, step-level evidence can be compared.
	if ev.Primary != nil && ev.Primary.Signature != "" && ev.Primary.Source == "step" && ev.Strength != model.StrengthLow && raw != nil {
		for i := range out.Jobs {
			d := &out.Jobs[i].Decision
			if d.Class != AlsoOnBase || out.Jobs[i].Job != ev.Primary.Job {
				continue
			}
			j := baseJobs[out.Jobs[i].Job]
			steps := j.FailedSteps()
			if len(steps) != 1 || j.ID == 0 {
				out.Limits = append(out.Limits, "Base failure signature unavailable: expected exactly one failed step.")
				break
			}
			if a.n >= 6 {
				out.Limits = append(out.Limits, "Base failure signature omitted: request budget exhausted.")
				break
			}
			a.n++
			path := fmt.Sprintf("%s/actions/jobs/%d/steps/%d/logs", repo, j.ID, steps[0].Number)
			body, err := raw.Download(path)
			if err != nil || len(body) >= ghapi.MaxDownload {
				out.Limits = append(out.Limits, "Base failure signature unavailable or log incomplete.")
				break
			}
			be := evidence.Analyze(model.RunData{Jobs: []model.Job{j}, Logs: []model.Log{{Source: "step", JobID: j.ID, Step: steps[0].Number, Lines: fetch.Lines(body), Complete: true}}})
			if be.Primary != nil && be.Strength != model.StrengthLow && be.Primary.Signature != "" && be.Primary.Signature == ev.Primary.Signature {
				d.Strength = "high"
				d.Reasons = append(d.Reasons, "The observed primary failure signatures match.")
			} else if be.Primary != nil && be.Strength != model.StrengthLow {
				d.Reasons = append(d.Reasons, "The observed primary failure signatures differ.")
			} else {
				out.Limits = append(out.Limits, "Base failure signature was not specific enough to compare.")
			}
			break
		}
	}
	// Count only base-branch commits after the observed baseline, never the PR
	// commits in baseline...head. Additional comparison uses the same request cap.
	var baseCmp struct {
		Status    string `json:"status"`
		Ahead     int    `json:"ahead_by"`
		Total     int    `json:"total_commits"`
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
		Commits []struct {
			SHA string `json:"sha"`
		} `json:"commits"`
	}
	cmpAvailable := false
	if selected != nil && baseSHA != "" && !strings.EqualFold(selected.SHA, baseSHA) {
		path := fmt.Sprintf("%s/compare/%s...%s", repo, url.PathEscape(selected.SHA), url.PathEscape(baseSHA))
		if err := a.get(path, &baseCmp); err == nil {
			cmpAvailable = true
		}
	}
	var shas []string
	for _, c := range baseCmp.Commits {
		shas = append(shas, c.SHA)
	}
	for i := range out.Jobs {
		d := &out.Jobs[i].Decision
		if d.Baseline == nil {
			d.BaseUntestedReason = "no executed baseline"
			continue
		}
		if selected == nil || !strings.EqualFold(d.Baseline.SHA, selected.SHA) {
			d.BaseUntestedReason = "a different job baseline was not compared"
			continue
		}
		if baseSHA != "" && !strings.EqualFold(d.Baseline.SHA, baseSHA) && !cmpAvailable {
			d.BaseUntestedReason = "base comparison unavailable or request budget exhausted"
			continue
		}
		d.BaseUntestedCommits, d.BaseUntestedReason = baseUnverified(d.Baseline.SHA, baseSHA, baseCmp.Status, baseCmp.MergeBase.SHA, baseCmp.Ahead, baseCmp.Total, shas, verified[out.Jobs[i].Job])
	}
	return out
}

// GitHub-provided names and commit text are untrusted even in JSON output.
func clean(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, ansi.Strip(v))
}
func sanitizeResult(out *RunResult) {
	for i := range out.Jobs {
		j := &out.Jobs[i]
		j.Job = clean(j.Job)
		d := &j.Decision
		if d.Baseline != nil {
			d.Baseline.Job = clean(d.Baseline.Job)
			d.Baseline.Branch = clean(d.Baseline.Branch)
		}
		if d.Range != nil {
			for k := range d.Range.Files {
				d.Range.Files[k] = clean(d.Range.Files[k])
			}
			for k := range d.Range.FilesInEvidence {
				d.Range.FilesInEvidence[k] = clean(d.Range.FilesInEvidence[k])
			}
			for k := range d.Range.Commits {
				d.Range.Commits[k].Subject = clean(d.Range.Commits[k].Subject)
				d.Range.Commits[k].Author = clean(d.Range.Commits[k].Author)
			}
		}
	}
}

// Roll up conservatively: differing or missing job classes cannot be flattened
// into a stronger claim about the entire run.
func rollup(jobs []JobResult) Decision {
	d := Decision{Class: Unknown, Strength: "unknown", Reasons: []string{"No single attribution covers every failed job."}}
	if len(jobs) == 0 {
		return d
	}
	c := jobs[0].Decision.Class
	if c == Unknown {
		return d
	}
	rank := map[string]int{"unknown": 0, "low": 1, "medium": 2, "high": 3}
	level := rank[jobs[0].Decision.Strength]
	for _, j := range jobs {
		if j.Decision.Class != c {
			return d
		}
		if rank[j.Decision.Strength] < level {
			level = rank[j.Decision.Strength]
		}
	}
	words := []string{"unknown", "low", "medium", "high"}
	return Decision{Class: c, Strength: words[level], Reasons: []string{"All analyzed failed jobs share this observed class; see individual job evidence and limits."}}
}
