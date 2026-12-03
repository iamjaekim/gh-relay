package target

import (
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/gitstate"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func mergedPRChecks(api ghapi.Getter, repoPath, sha string) *model.MergedPRChecks {
	var prs []struct {
		Number         int     `json:"number"`
		MergedAt       *string `json:"merged_at"`
		MergeCommitSHA string  `json:"merge_commit_sha"`
		Head           struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := api.Get(repoPath+"/commits/"+sha+"/pulls?per_page=30", &prs); err != nil {
		return nil
	}
	for _, pr := range prs {
		// An associated PR is not necessarily the PR that produced this commit.
		// Never present the same SHA as separate PR-head evidence.
		if pr.Number <= 0 || pr.MergedAt == nil || pr.MergeCommitSHA != sha || pr.Head.SHA == "" || pr.Head.SHA == sha {
			continue
		}
		ctx := &model.MergedPRChecks{Number: pr.Number, HeadSHA: pr.Head.SHA}
		checks, checkErr, statusErr := readChecks(api, repoPath, pr.Head.SHA, true)
		ctx.Checks = checks
		ctx.ChecksIncomplete = checkErr != nil || statusErr != nil
		if c, err := getCommit(api, repoPath, pr.Head.SHA); err == nil {
			ctx.SkipCI = gitstate.HasSkipMarker(c.Commit.Message)
		}
		return ctx
	}
	return nil
}
