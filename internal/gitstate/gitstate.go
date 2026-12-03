// Package gitstate reads the local working copy with plain git commands.
package gitstate

import (
	"bytes"
	"os/exec"
	"strings"

	"github.com/iamjaekim/gh-relay/internal/model"
)

// Runner executes git and returns trimmed stdout.
type Runner func(args ...string) (string, error)

// ExecRunner runs the real git binary in the current directory.
func ExecRunner(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// Read returns the local state. Outside a git repository InRepo is false and
// no error is returned.
func Read(git Runner) model.LocalState {
	if git == nil {
		git = ExecRunner
	}
	var st model.LocalState
	if out, err := git("rev-parse", "--is-inside-work-tree"); err != nil || out != "true" {
		return st
	}
	st.InRepo = true
	st.HeadSHA, _ = git("rev-parse", "HEAD")
	if b, err := git("symbolic-ref", "--quiet", "--short", "HEAD"); err == nil && b != "" {
		st.Branch = b
	} else {
		st.Detached = true
	}
	if out, err := git("status", "--porcelain", "--untracked-files=no"); err == nil && out != "" {
		st.Dirty = true
	}
	if msg, err := git("log", "-1", "--format=%B"); err == nil {
		st.SkipCI = HasSkipMarker(msg)
	}
	// HEAD is pushed if any remote-tracking branch contains it.
	if st.HeadSHA != "" {
		out, err := git("branch", "-r", "--contains", st.HeadSHA)
		st.Unpushed = err != nil || strings.TrimSpace(out) == ""
	}
	return st
}

var skipMarkers = []string{"[skip ci]", "[ci skip]", "[no ci]", "[skip actions]", "[actions skip]"}

// HasSkipMarker reports whether a commit message contains a GitHub Actions skip marker.
func HasSkipMarker(msg string) bool {
	m := strings.ToLower(msg)
	for _, k := range skipMarkers {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}
