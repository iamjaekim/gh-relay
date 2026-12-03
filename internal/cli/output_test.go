package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

func TestOutputGoldens(t *testing.T) {
	dirs, err := filepath.Glob("../evidence/testdata/*/run.json")
	if err != nil || len(dirs) == 0 {
		t.Fatal("no fixtures", err)
	}
	for _, path := range dirs {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
			var meta struct {
				Run  model.Run      `json:"run"`
				Jobs []model.Job    `json:"jobs"`
				Logs []model.Log    `json:"logs"`
				Gaps []model.LogGap `json:"gaps"`
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(b, &meta); err != nil {
				t.Fatal(err)
			}
			d := model.RunData{Run: meta.Run, Jobs: meta.Jobs, Gaps: meta.Gaps}
			for _, lg := range meta.Logs {
				b, err := os.ReadFile(filepath.Join(filepath.Dir(path), "logs", fmt.Sprintf("%d_%d_%s.log", lg.JobID, lg.Step, lg.Source)))
				if err != nil {
					t.Fatal(err)
				}
				lg.Lines = fetch.Lines(b)
				d.Logs = append(d.Logs, lg)
			}
			verdict := model.VerdictFailed
			if meta.Run.Conclusion == "success" {
				verdict = model.VerdictPassed
			}
			out := Output{SchemaVersion: "0.1", Resolution: model.Resolution{Target: model.Target{Host: "github.com", Owner: "fixture", Repo: filepath.Base(filepath.Dir(path)), SHA: meta.Run.HeadSHA, Source: "run_id"}, Verdict: verdict, Runs: []model.Run{meta.Run}, UnrelatedRuns: []model.Run{}, OtherChecks: []model.Check{}, Notes: []string{}}, Evidence: []model.RunEvidence{}, Limits: []string{}}
			if verdict == model.VerdictFailed {
				out.Evidence = append(out.Evidence, model.RunEvidence{RunID: meta.Run.ID, Workflow: meta.Run.Workflow, URL: meta.Run.URL, Evidence: evidence.Analyze(d)})
			}
			for _, format := range []string{"json", "brief"} {
				var buf bytes.Buffer
				opts := options{json: format == "json", maxLines: 200, maxBytes: 65536}
				if err := writeOutput(&buf, out, opts); err != nil {
					t.Fatal(err)
				}
				golden := filepath.Join("testdata", "output", filepath.Base(filepath.Dir(path))+"."+format+".golden")
				if os.Getenv("UPDATE_GOLDEN") == "1" {
					if err := os.MkdirAll(filepath.Dir(golden), 0755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(golden, buf.Bytes(), 0644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(golden)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(want, buf.Bytes()) {
					t.Errorf("%s differs; review and run UPDATE_GOLDEN=1 go test ./internal/cli", golden)
				}
			}
		})
	}
}

func TestExplainUsesSameEngineAndPureJSON(t *testing.T) {
	deps := fakeDeps("t")
	a := api()
	a["repos/octo/app/actions/runs/123"] = `{"id":123,"name":"CI","run_number":7,"run_attempt":2,"event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567","html_url":"https://github.com/octo/app/actions/runs/123"}`
	deps.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	code, out, stderr := exec(t, deps, "explain", "123", "--json", "--max-lines", "1")
	if code != ExitOK || stderr != "" {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
	var got Output
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got.Target.Source != "run_id" || len(got.Runs) != 1 || got.Runs[0].ID != 123 || got.Runs[0].Number != 7 || got.Runs[0].Attempt != 2 {
		t.Fatalf("wrong identity %+v", got)
	}
	if strings.Count(out, "\n") != 1 || !got.Budget.Compacted || got.Budget.Truncated {
		t.Fatalf("bad line budget: %s", out)
	}
	// Missing jobs are unknown evidence, not a fabricated cause.
	if len(got.Evidence) != 1 || got.Evidence[0].Evidence.Strength != model.StrengthUnknown || got.Evidence[0].Error == "" {
		t.Fatalf("unknown lost: %+v", got.Evidence)
	}
	code, out, stderr = exec(t, deps, "explain", "123", "--json", "--exit-status")
	if code != ExitCIFailed || stderr != "" || !json.Valid([]byte(out)) {
		t.Fatalf("code=%d stderr=%s", code, stderr)
	}
}

func TestCIExitCodes(t *testing.T) {
	for v, want := range map[model.Verdict]int{model.VerdictFailed: 10, model.VerdictPassed: 0, model.VerdictRunning: 11, model.VerdictNeedsApproval: 11, model.VerdictNoRun: 12, model.VerdictUnknown: 12} {
		if got := ciExitCode(v); got != want {
			t.Errorf("%s=%d want %d", v, got, want)
		}
	}
	code, _, _ := exec(t, fakeDeps(""), "--json", "--exit-status")
	if code != ExitAuth {
		t.Fatal(code)
	}
}

func TestInvalidOutputOptions(t *testing.T) {
	for _, args := range [][]string{{"--max-lines", "0"}, {"--max-bytes", "-1"}, {"explain", "0"}, {"explain", "123", "--run", "456"}, {"explain", "123", "--branch", "main"}, {"explain", "123", "--json", "--brief"}, {"--run", "-1"}, {"--json", "--max-bytes", "5"}} {
		code, out, _ := exec(t, fakeDeps("t"), args...)
		if code != ExitUsage || out != "" {
			t.Errorf("%v code=%d stdout=%q", args, code, out)
		}
	}
}

func TestBudgetPrunesWithoutMutatingPrimary(t *testing.T) {
	original := Output{SchemaVersion: SchemaVersion, Resolution: model.Resolution{Verdict: model.VerdictFailed}, Evidence: []model.RunEvidence{{Evidence: model.Evidence{Primary: &model.Candidate{Text: "에러: expected 1 got 2", Context: []string{strings.Repeat("more", 3000)}}, Strength: model.StrengthHigh, Supporting: []model.Candidate{{Text: strings.Repeat("x", 5000)}}}}}}
	opts := options{json: true, maxLines: 1, maxBytes: 1800}
	var buf bytes.Buffer
	if err := writeOutput(&buf, original, opts); err != nil {
		t.Fatal(err)
	}
	if !fits(buf.Bytes(), opts) || !utf8.Valid(buf.Bytes()) || !json.Valid(buf.Bytes()) {
		t.Fatal("invalid bounded JSON")
	}
	var got Output
	_ = json.Unmarshal(buf.Bytes(), &got)
	if !got.Budget.Truncated || len(got.Budget.Omitted) == 0 || got.Evidence[0].Evidence.Primary.Text != original.Evidence[0].Evidence.Primary.Text {
		t.Fatalf("bad budget %+v", got)
	}
	if len(original.Evidence[0].Evidence.Primary.Context) != 1 || len(original.Evidence[0].Evidence.Supporting) != 1 {
		t.Fatal("budget mutated engine output")
	}
}

func TestBriefBudgetIsBoundedUTF8(t *testing.T) {
	var buf bytes.Buffer
	opts := options{maxLines: 2, maxBytes: 120}
	out := Output{Resolution: model.Resolution{Verdict: model.VerdictFailed, Notes: []string{strings.Repeat("에러", 100)}}}
	if err := writeOutput(&buf, out, opts); err != nil {
		t.Fatal(err)
	}
	if !fits(buf.Bytes(), opts) || !utf8.Valid(buf.Bytes()) || !strings.Contains(buf.String(), "truncated") {
		t.Fatal(buf.String())
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("closed pipe") }
func TestOutputWriteError(t *testing.T) {
	if err := writeOutput(brokenWriter{}, Output{}, options{json: true, maxLines: 200, maxBytes: 65536}); err == nil {
		t.Fatal("lost writer error")
	}
}

func TestBudgetExactBoundaryAndNoPartialJSON(t *testing.T) {
	out := Output{SchemaVersion: SchemaVersion, Resolution: model.Resolution{Verdict: model.VerdictPassed}}
	var buf bytes.Buffer
	if err := writeOutput(&buf, out, options{json: true, maxLines: 1, maxBytes: 1024}); err != nil {
		t.Fatal(err)
	}
	// Max byte metadata changes encoded length; find a stable exact fixed point.
	n := buf.Len()
	for i := 0; i < 10; i++ {
		buf.Reset()
		if err := writeOutput(&buf, out, options{json: true, maxLines: 1, maxBytes: n + 20}); err != nil {
			t.Fatal(err)
		}
		if buf.Len() == n {
			break
		}
		n = buf.Len()
	}
	buf.Reset()
	if err := writeOutput(&buf, out, options{json: true, maxLines: 1, maxBytes: n}); err != nil || buf.Len() != n {
		t.Fatalf("exact limit failed: len=%d want=%d err=%v", buf.Len(), n, err)
	}
	buf.Reset()
	if err := writeOutput(&buf, out, options{json: true, maxLines: 1, maxBytes: n - 1}); err == nil || buf.Len() != 0 {
		t.Fatalf("must refuse without partial stdout: len=%d err=%v", buf.Len(), err)
	}
}

func TestFailedRunCapIsVisible(t *testing.T) {
	deps := fakeDeps("t")
	a := api()
	path := "repos/octo/app/actions/runs?head_sha=abc1234567&per_page=100"
	var entries []map[string]any
	for i := 1; i <= 4; i++ {
		entries = append(entries, map[string]any{"id": i, "name": "CI", "run_number": i, "run_attempt": 1, "event": "push", "status": "completed", "conclusion": "failure", "head_sha": "abc1234567"})
	}
	b, _ := json.Marshal(map[string]any{"workflow_runs": entries})
	a[path] = string(b)
	deps.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	code, out, stderr := exec(t, deps, "--json")
	var got Output
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if code != 0 || stderr != "" || len(got.Runs) != 4 || len(got.Evidence) != 3 || len(got.Limits) != 1 || !strings.Contains(got.Limits[0], "3 of 4") {
		t.Fatalf("cap hidden: code=%d output=%s stderr=%s", code, out, stderr)
	}
}

func TestLogsRejectsMisleadingJSON(t *testing.T) {
	code, out, _ := exec(t, fakeDeps("t"), "logs", "123", "--json")
	if code != ExitUsage || out != "" {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
}
