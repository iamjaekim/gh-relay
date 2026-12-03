// Command fixturegen snapshots a real run into evidence test fixtures:
// jobs.json plus one file per fetched failure log. Review and sanitize the
// output before committing it.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func main() {
	repo := flag.String("repo", "", "OWNER/REPO")
	runID := flag.Int64("run", 0, "run ID")
	out := flag.String("out", "", "output directory")
	flag.Parse()
	parts := strings.SplitN(*repo, "/", 2)
	api, err := ghapi.New("github.com")
	check(err)
	raw, err := ghapi.NewRaw("github.com")
	check(err)
	var run struct {
		ID      int64  `json:"id"`
		Attempt int    `json:"run_attempt"`
		Name    string `json:"name"`
		Number  int    `json:"run_number"`
		Status  string `json:"status"`
		Concl   string `json:"conclusion"`
	}
	check(api.Get(fmt.Sprintf("repos/%s/actions/runs/%d", *repo, *runID), &run))
	f := &fetch.Fetcher{API: api, Raw: raw, Owner: parts[0], Repo: parts[1]}
	data, err := f.Collect(model.Run{ID: run.ID, Attempt: run.Attempt, Workflow: run.Name, Number: run.Number, Status: run.Status, Conclusion: run.Concl})
	check(err)
	check(os.MkdirAll(filepath.Join(*out, "logs"), 0o755))
	meta, _ := json.MarshalIndent(struct {
		Run  model.Run      `json:"run"`
		Jobs []model.Job    `json:"jobs"`
		Logs []model.Log    `json:"logs"`
		Gaps []model.LogGap `json:"gaps"`
	}{data.Run, data.Jobs, data.Logs, data.Gaps}, "", "  ")
	check(os.WriteFile(filepath.Join(*out, "run.json"), meta, 0o644))
	for _, lg := range data.Logs {
		name := fmt.Sprintf("%d_%d_%s.log", lg.JobID, lg.Step, lg.Source)
		check(os.WriteFile(filepath.Join(*out, "logs", name), []byte(strings.Join(lg.Lines, "\n")+"\n"), 0o644))
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
