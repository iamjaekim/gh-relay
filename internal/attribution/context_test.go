package attribution

import (
	"github.com/iamjaekim/gh-relay/internal/model"
	"reflect"
	"testing"
)

func TestEvidenceFilesAreConservative(t *testing.T) {
	tests := []struct {
		name, text  string
		files, want []string
	}{
		{"exact relative", "backend/src/app.go:42: failure", []string{"backend/src/app.go", "src/app.go"}, []string{"backend/src/app.go"}},
		{"unique absolute suffix", "/home/runner/work/app/backend/src/app.go:42: failure", []string{"backend/src/app.go", "other/app.go"}, []string{"backend/src/app.go"}},
		{"ambiguous absolute suffix", "/home/runner/work/app/backend/src/app.go:42: failure", []string{"backend/src/app.go", "src/app.go"}, []string{}},
		{"no basename guessing", "app.go:42: failure", []string{"backend/src/app.go", "other/app.go"}, []string{}},
		{"substring not path", "notbackend/src/app.go:42", []string{"backend/src/app.go"}, []string{}},
		{"windows separators", `backend\src\app.go:42`, []string{"backend/src/app.go"}, []string{"backend/src/app.go"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev := model.Evidence{Primary: &model.Candidate{Job: "Backend", Text: tt.text}}
			got := evidenceFiles("Backend", ev, tt.files, true)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v want %#v", got, tt.want)
			}
		})
	}
}
func TestEvidenceFilesAreScopedToJob(t *testing.T) {
	ev := model.Evidence{Primary: &model.Candidate{Job: "other", Text: "src/a.go:1"}, Supporting: []model.Candidate{{Job: "Backend", Text: "src/b.go:9"}}}
	got := evidenceFiles("Backend", ev, []string{"src/a.go", "src/b.go"}, true)
	if !reflect.DeepEqual(got, []string{"src/b.go"}) {
		t.Fatal(got)
	}
}
func TestBaseUnverified(t *testing.T) {
	cases := []struct {
		name, b, base, status, merge string
		ahead, total                 int
		commits                      []string
		verified                     map[string]bool
		want                         *int
	}{
		{name: "same base", b: "aa", base: "aa", want: ptr(0)},
		{name: "unknown base", b: "aa", want: nil},
		{name: "only unverified base commits", b: "aa", base: "dd", status: "ahead", merge: "aa", ahead: 3, total: 3, commits: []string{"bb", "cc", "dd"}, verified: map[string]bool{"bb": true}, want: ptr(2)},
		{name: "missing compare", b: "aa", base: "bb", want: nil},
		{name: "truncated", b: "aa", base: "dd", status: "ahead", merge: "aa", ahead: 3, total: 3, commits: []string{"bb", "cc"}, want: nil},
		{name: "diverged", b: "aa", base: "dd", status: "diverged", merge: "zz", ahead: 1, total: 1, commits: []string{"dd"}, want: nil},
		{name: "duplicates", b: "aa", base: "dd", status: "ahead", merge: "aa", ahead: 2, total: 2, commits: []string{"dd", "dd"}, want: nil},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := baseUnverified(tt.b, tt.base, tt.status, tt.merge, tt.ahead, tt.total, tt.commits, tt.verified)
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) || (got == nil && reason == "") {
				t.Fatalf("got %v reason %q want %v", got, reason, tt.want)
			}
		})
	}
}
func ptr(n int) *int { return &n }

func TestIncompleteFilesDoNotAllowAbsoluteSuffixGuess(t *testing.T) {
	e := model.Evidence{Primary: &model.Candidate{Job: "j", Text: "/root/backend/src/a.go:3"}}
	if x := evidenceFiles("j", e, []string{"backend/src/a.go"}, false); len(x) != 0 {
		t.Fatal(x)
	}
}
