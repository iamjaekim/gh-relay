package gitstate

import (
	"errors"
	"strings"
	"testing"
)

func fake(m map[string]string) Runner {
	return func(args ...string) (string, error) {
		k := strings.Join(args, " ")
		if v, ok := m[k]; ok {
			return v, nil
		}
		return "", errors.New("fail: " + k)
	}
}

func TestOutsideRepo(t *testing.T) {
	if st := Read(fake(nil)); st.InRepo {
		t.Fatal("expected not in repo")
	}
}

func TestCleanPushedBranch(t *testing.T) {
	st := Read(fake(map[string]string{
		"rev-parse --is-inside-work-tree":         "true",
		"rev-parse HEAD":                          "abc",
		"symbolic-ref --quiet --short HEAD":       "main",
		"status --porcelain --untracked-files=no": "",
		"branch -r --contains abc":                "  origin/main",
	}))
	if !st.InRepo || st.Branch != "main" || st.Dirty || st.Unpushed || st.Detached {
		t.Fatalf("%+v", st)
	}
}

func TestDirtyDetachedUnpushed(t *testing.T) {
	st := Read(fake(map[string]string{
		"rev-parse --is-inside-work-tree":         "true",
		"rev-parse HEAD":                          "def",
		"status --porcelain --untracked-files=no": " M main.go",
		"branch -r --contains def":                "",
	}))
	if !st.Detached || !st.Dirty || !st.Unpushed {
		t.Fatalf("%+v", st)
	}
}

func TestSkipMarker(t *testing.T) {
	if !HasSkipMarker("fix: thing (#67) [Skip CI]") || HasSkipMarker("skip the ci step") {
		t.Fatal("skip marker detection")
	}
}
