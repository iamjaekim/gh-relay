package fetch

import (
	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"testing"
)

type timeoutRaw struct {
	calls      []string
	jobTimeout bool
}

func (r *timeoutRaw) Download(p string) ([]byte, error) {
	r.calls = append(r.calls, p)
	if r.jobTimeout && strings.Contains(p, "/steps/") {
		return nil, &ghapi.Error{Kind: ghapi.KindNotFound}
	}
	return nil, &ghapi.Error{Kind: ghapi.KindTimeout, Hint: "request timed out"}
}
func TestTimeoutDoesNotTriggerRepeatedFallbacks(t *testing.T) {
	for _, jobTimeout := range []bool{false, true} {
		r := &timeoutRaw{jobTimeout: jobTimeout}
		f := &Fetcher{API: manyJobs(1), Raw: r, Owner: "o", Repo: "r"}
		d, e := f.Collect(model.Run{ID: 1, Attempt: 1})
		if e != nil {
			t.Fatal(e)
		}
		want := 1
		if jobTimeout {
			want = 2
		}
		if len(r.calls) != want || len(d.Logs) != 0 || len(d.Gaps) != 1 || d.Gaps[0].Reason != "timeout" {
			t.Fatalf("calls=%v data=%+v", r.calls, d)
		}
		ev := evidence.Analyze(d)
		if ev.Coverage == "full" || ev.Primary != nil {
			t.Fatalf("timeout became full evidence: %+v", ev)
		}
	}
}
