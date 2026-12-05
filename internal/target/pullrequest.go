package target

import (
	"fmt"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"regexp"
	"strings"
)

type pullRequest struct {
	Number int `json:"number"`
	Head   struct {
		SHA  string `json:"sha"`
		Ref  string `json:"ref"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		SHA  string `json:"sha"`
		Ref  string `json:"ref"`
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"base"`
	MergeSHA string `json:"merge_commit_sha"`
}

var fullSHA = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)

func getPR(api ghapi.Getter, path string, n int) (*pullRequest, error) {
	var p pullRequest
	if e := api.Get(fmt.Sprintf("%s/pulls/%d", path, n), &p); e != nil {
		return nil, fmt.Errorf("PR #%d: %w", n, e)
	}
	if p.Number != n || !fullSHA.MatchString(p.Head.SHA) {
		return nil, fmt.Errorf("PR #%d has no valid HEAD commit; refusing to substitute another commit", n)
	}
	return &p, nil
}
func prRunMatches(r apiRun, p *pullRequest) bool {
	if !strings.EqualFold(r.HeadSHA, p.Head.SHA) || !CommitEvent(r.Event) || r.Event == "pull_request_target" || r.Event == "merge_group" {
		return false
	}
	if r.Event == "pull_request" && len(r.PullRequests) > 0 {
		for _, pr := range r.PullRequests {
			if pr.Number == p.Number {
				return true
			}
		}
		return false
	}
	return true
}
