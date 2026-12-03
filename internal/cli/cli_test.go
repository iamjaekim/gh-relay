package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/repository"

	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
)

type fakeAPI map[string]string

func (f fakeAPI) Get(path string, v interface{}) error {
	body, ok := f[path]
	if !ok {
		return errors.New("404 " + path)
	}
	return json.Unmarshal([]byte(body), v)
}

func api() fakeAPI {
	return fakeAPI{
		"repos/octo/app":              `{"default_branch":"main"}`,
		"repos/octo/app/commits/main": `{"sha":"abc1234567"}`,
		"repos/octo/app/actions/runs?head_sha=abc1234567&per_page=100": `{"workflow_runs":[{"id":1,"name":"CI","run_number":3,"run_attempt":1,"event":"push","status":"completed","conclusion":"failure","head_sha":"abc1234567","html_url":"https://github.com/octo/app/actions/runs/1"}]}`,
		"repos/octo/app/commits/abc1234567/check-runs?per_page=100":    `{"check_runs":[]}`,
		"repos/octo/app/commits/abc1234567/status":                     `{"statuses":[]}`,
	}
}

func fakeDeps(token string) Deps {
	return Deps{
		TokenLookup: func(string) (string, string) {
			if token == "" {
				return "", ""
			}
			return token, "oauth_token"
		},
		CurrentRepo: func() (repository.Repository, error) {
			return repository.Repository{Host: "github.com", Owner: "octo", Name: "app"}, nil
		},
		Git:       func(...string) (string, error) { return "", errors.New("no git") },
		NewClient: func(string) (ghapi.Getter, error) { return api(), nil },
		NewRaw:    func(string) (fetch.Downloader, error) { return fakeRaw{}, nil },
	}
}

func exec(t *testing.T, deps Deps, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut, deps)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	code, out, _ := exec(t, fakeDeps("t"), "--version")
	if code != ExitOK || !strings.HasPrefix(out, "gh-relay ") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestJSONIsPureAndHasNoToken(t *testing.T) {
	code, out, errOut := exec(t, fakeDeps("ghp_secret"), "--json")
	if code != ExitOK || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	var res Output
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if res.SchemaVersion != SchemaVersion || res.Verdict != model.VerdictFailed || res.Target.Source != "default_branch" {
		t.Fatalf("unexpected %+v", res)
	}
	if strings.Contains(out, "ghp_secret") {
		t.Fatal("token leaked")
	}
}

func TestBriefText(t *testing.T) {
	code, out, _ := exec(t, fakeDeps("t"), "--brief")
	if code != ExitOK || !strings.HasPrefix(out, "FAILED  octo/app @ abc1234 on main") || !strings.Contains(out, "✗ CI #3") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestMissingAuthExitCode(t *testing.T) {
	code, out, errOut := exec(t, fakeDeps(""), "--json")
	if code != ExitAuth || out != "" || !strings.Contains(errOut, "gh auth login") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestRepoFlagOutsideCloneUsesDefaultBranch(t *testing.T) {
	deps := fakeDeps("t")
	deps.CurrentRepo = func() (repository.Repository, error) { return repository.Repository{}, errors.New("no git") }
	code, out, _ := exec(t, deps, "--json", "-R", "octo/app")
	if code != ExitOK || !strings.Contains(out, `"source": "default_branch"`) {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestOutsideRepoIsUsageError(t *testing.T) {
	deps := fakeDeps("t")
	deps.CurrentRepo = func() (repository.Repository, error) { return repository.Repository{}, errors.New("no git") }
	code, _, errOut := exec(t, deps)
	if code != ExitUsage || !strings.Contains(errOut, "--repo") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
}

func TestJSONAndBriefConflict(t *testing.T) {
	code, _, _ := exec(t, fakeDeps("t"), "--json", "--brief")
	if code != ExitUsage {
		t.Fatalf("code=%d", code)
	}
}

type fakeRaw map[string][]byte

func (f fakeRaw) Download(p string) ([]byte, error) {
	if b, ok := f[p]; ok {
		return b, nil
	}
	return nil, &ghapi.Error{Kind: ghapi.KindNotFound, Status: 404, Path: p}
}

func TestLogsRejectsRunNumberLikeInput(t *testing.T) {
	code, _, errOut := exec(t, fakeDeps("t"), "logs", "#30")
	if code != ExitUsage || !strings.Contains(errOut, "run ID") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
}
