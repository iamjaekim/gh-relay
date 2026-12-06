package evidence

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/model"
)

type fixtureLabel struct {
	Primary    string   `json:"primary"`
	Strength   string   `json:"strength"`
	Demoted    []string `json:"demoted"`
	Supporting string   `json:"supporting"`
	Hint       string   `json:"hint"`
	External   bool     `json:"external"`
}

func loadFixture(t *testing.T, dir string) model.RunData {
	t.Helper()
	var meta struct {
		Run  model.Run      `json:"run"`
		Jobs []model.Job    `json:"jobs"`
		Logs []model.Log    `json:"logs"`
		Gaps []model.LogGap `json:"gaps"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &meta); err != nil {
		t.Fatal(err)
	}
	d := model.RunData{Run: meta.Run, Jobs: meta.Jobs, Gaps: meta.Gaps}
	for _, lg := range meta.Logs {
		body, err := os.ReadFile(filepath.Join(dir, "logs", fmt.Sprintf("%d_%d_%s.log", lg.JobID, lg.Step, lg.Source)))
		if err != nil {
			t.Fatal(err)
		}
		lg.Lines = fetch.Lines(body)
		d.Logs = append(d.Logs, lg)
	}
	return d
}

func TestFixtures(t *testing.T) {
	var labels map[string]fixtureLabel
	b, err := os.ReadFile("testdata/labels.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &labels); err != nil {
		t.Fatal(err)
	}
	for name, want := range labels {
		t.Run(name, func(t *testing.T) {
			ev := Analyze(loadFixture(t, filepath.Join("testdata", name)))
			got := ""
			if ev.Primary != nil {
				got = ev.Primary.Text
			}
			if want.Primary == "" && got != "" || want.Primary != "" && !strings.Contains(got, want.Primary) {
				t.Errorf("primary = %q, want contains %q", got, want.Primary)
			}
			if string(ev.Strength) != want.Strength {
				t.Errorf("strength = %s (%s), want %s", ev.Strength, ev.Reason, want.Strength)
			}
			for _, d := range want.Demoted {
				found := false
				for _, x := range ev.Demoted {
					found = found || x.Job == d
				}
				if !found {
					t.Errorf("job %q should be demoted; demoted=%+v", d, ev.Demoted)
				}
			}
			if ev.Primary != nil && ev.Primary.Job == "CI result" {
				t.Errorf("summary job chosen as primary")
			}
			if want.Supporting != "" && !anySupporting(ev, want.Supporting) {
				t.Errorf("supporting %+v missing %q", ev.Supporting, want.Supporting)
			}
			if want.Hint != "" && !strings.Contains(strings.Join(ev.ToolHints, "\n"), want.Hint) {
				t.Errorf("hints %v missing %q", ev.ToolHints, want.Hint)
			}
			if want.External != (len(ev.External) > 0) {
				t.Errorf("external = %v", ev.External)
			}
			if testing.Verbose() {
				t.Logf("primary: %s\n  strength: %s (%s)\n  supporting: %d other: %d demoted: %v", got, ev.Strength, ev.Reason, len(ev.Supporting), ev.OtherCandidates, ev.Demoted)
			}
		})
	}
}

func anySupporting(ev model.Evidence, s string) bool {
	for _, c := range ev.Supporting {
		if strings.Contains(c.Text, s) {
			return true
		}
	}
	return false
}

func run(jobs []model.Job, logs ...model.Log) model.RunData {
	return model.RunData{Jobs: jobs, Logs: logs}
}

func TestPackageNamesAreNotErrors(t *testing.T) {
	lg := model.Log{Source: "step", JobID: 1, Step: 2, Complete: true, Lines: []string{
		"  proxy | GET https://registry.npmjs.org:443/error-ex",
		"  proxy | GET https://registry.npmjs.org:443/@poppinss/exception",
		"installed error-stack-parser-es@1.0.5",
		"src/a.ts(3,1): error TS2304: Cannot find name 'foo'.",
		"##[error]Process completed with exit code 2.",
	}}
	ev := Analyze(run([]model.Job{{ID: 1, Name: "build"}}, lg))
	if ev.Primary == nil || !strings.Contains(ev.Primary.Text, "TS2304") {
		t.Fatalf("primary %+v", ev.Primary)
	}
}

func TestJobLogUsesFailingSectionNotEarlierLint(t *testing.T) {
	lg := model.Log{Source: "job", JobID: 1, Complete: true, Lines: []string{
		"##[group]Run npm run lint", "npm run lint", "##[endgroup]",
		"src/a.ts 7:5 error ES2015 module syntax is preferred over namespaces",
		"##[error]Process completed with exit code 1.",
		"##[group]Run npm test", "npm test", "##[endgroup]",
		"MongoServerSelectionError: connection refused 'driver'",
		"##[error]Process completed with exit code 1.",
	}}
	ev := Analyze(run([]model.Job{{ID: 1, Name: "backend"}}, lg))
	if ev.Primary == nil || !strings.HasPrefix(ev.Primary.Text, "MongoServerSelectionError") {
		t.Fatalf("primary %+v", ev.Primary)
	}
	if ev.Strength == model.StrengthHigh {
		t.Fatalf("job-log fallback must not be high: %s", ev.Strength)
	}
}

func TestNoLogsIsUnknown(t *testing.T) {
	ev := Analyze(model.RunData{Gaps: []model.LogGap{{JobID: 1, Step: 3, Reason: "not_found"}}})
	if ev.Strength != model.StrengthUnknown || ev.Primary != nil || len(ev.Limits) != 1 || ev.Coverage != "none" {
		t.Fatalf("%+v", ev)
	}
}

func TestMatrixLegsGroupTogether(t *testing.T) {
	mk := func(id int64) model.Log {
		return model.Log{Source: "step", JobID: id, Step: 4, Complete: true, Lines: []string{
			"FAIL tests/a.test.ts (12.3 s)", "AssertionError: expected 2 to equal 1", "##[error]Process completed with exit code 1."}}
	}
	ev := Analyze(run([]model.Job{{ID: 1, Name: "test (3.11)"}, {ID: 2, Name: "test (3.12)"}}, mk(1), mk(2)))
	if len(ev.Groups) != 1 || len(ev.Groups[0].Jobs) != 2 {
		t.Fatalf("groups %+v", ev.Groups)
	}
}

func TestRunWithoutJobs(t *testing.T) {
	ev := Analyze(model.RunData{Run: model.Run{ID: 9, Conclusion: "failure"}})
	if ev.Primary != nil || !strings.Contains(ev.Reason, "no jobs") {
		t.Fatalf("%+v", ev)
	}
}

func TestGateJobWithAnnotationIsDemoted(t *testing.T) {
	gate := model.Log{Source: "step", JobID: 1, Step: 2, Complete: true, Lines: []string{
		"##[error]linux-tests did not succeed (result: failure).", "##[error]Process completed with exit code 1."}}
	real := model.Log{Source: "step", JobID: 2, Step: 5, Complete: true, Lines: []string{
		"AssertionError: expected 'here' in workspace", "##[error]Process completed with exit code 1."}}
	ev := Analyze(run([]model.Job{{ID: 1, Name: "PR Gate"}, {ID: 2, Name: "linux-tests"}}, gate, real))
	if ev.Primary == nil || ev.Primary.Job != "linux-tests" || len(ev.Demoted) != 1 {
		t.Fatalf("primary %+v demoted %+v", ev.Primary, ev.Demoted)
	}
}

func TestCMakeErrorBlockPrefersExplanationOverCommandDump(t *testing.T) {
	dump := "'/usr/bin/ninja' '-C' '/w/build' '-t' 'restat' " + strings.Repeat("'/w/build/libc/src/x/cmake_install.cmake' ", 20)
	lg := model.Log{Source: "step", JobID: 1, Step: 2, Complete: true, Lines: []string{
		"-- LIBC_CONF_PRINTF_DISABLE_STRERROR: OFF",
		"CMake Error:", "  Running", "", "   " + dump, "", "  failed with:", "", "   not enough memory", "",
		"CMake Generate step failed.  Build files cannot be regenerated correctly.",
		"##[error]Process completed with exit code 1.",
	}}
	jobs := []model.Job{{ID: 1, Name: "build", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 2, Name: "Configure", Status: "completed", Conclusion: "failure"}}}}
	ev := Analyze(run(jobs, lg))
	if ev.Primary == nil || !strings.Contains(ev.Primary.Text, "not enough memory") || strings.Contains(ev.Primary.Text, "ninja") {
		t.Fatalf("primary = %+v", ev.Primary)
	}
	if len(ev.Primary.Context) == 0 {
		t.Fatal("CMake block context missing")
	}
	for _, c := range ev.Primary.Context {
		if len(c) > 160 {
			t.Fatalf("context not bounded: %d", len(c))
		}
	}
}

func TestCMakeErrorAtUsesInlineMessage(t *testing.T) {
	lg := model.Log{Source: "step", JobID: 1, Step: 2, Complete: true, Lines: []string{
		"CMake Error at CMakeLists.txt:12 (find_package):", "  Could not find a package configuration file provided by \"Foo\".", "",
		"-- Configuring incomplete, errors occurred!", "##[error]Process completed with exit code 1.",
	}}
	jobs := []model.Job{{ID: 1, Name: "build", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 2, Name: "Configure", Status: "completed", Conclusion: "failure"}}}}
	ev := Analyze(run(jobs, lg))
	if ev.Primary == nil || !strings.Contains(ev.Primary.Text, "Could not find a package configuration file") {
		t.Fatalf("primary = %+v", ev.Primary)
	}
}

func TestLongPathDumpTailIsNotHighStrength(t *testing.T) {
	dump := "'/usr/bin/tool' " + strings.Repeat("'/w/build/a/b/c/file.cmake' ", 20)
	lg := model.Log{Source: "step", JobID: 1, Step: 2, Complete: true, Lines: []string{dump, "##[error]Process completed with exit code 1."}}
	jobs := []model.Job{{ID: 1, Name: "build", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 2, Name: "Configure", Status: "completed", Conclusion: "failure"}}}}
	ev := Analyze(run(jobs, lg))
	if ev.Strength == model.StrengthHigh {
		t.Fatalf("path dump reported as HIGH: %+v %s", ev.Primary, ev.Reason)
	}
}
