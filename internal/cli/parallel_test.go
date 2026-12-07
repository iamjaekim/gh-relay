package cli

import (
	"encoding/json"
	"fmt"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
	"sync"
	"testing"
	"time"
)

type concurrentRaw struct {
	mu                  sync.Mutex
	active, peak, calls int
}

func (r *concurrentRaw) Download(string) ([]byte, error) {
	r.mu.Lock()
	r.active++
	r.calls++
	r.peak = max(r.peak, r.active)
	r.mu.Unlock()
	time.Sleep(10 * time.Millisecond)
	r.mu.Lock()
	r.active--
	r.mu.Unlock()
	return []byte("Error: expected 2 got 1"), nil
}
func TestCLICollectsAllLogsWithFourWorkers(t *testing.T) {
	a := api()
	jobs := []map[string]any{}
	for i := 0; i < 17; i++ {
		jobs = append(jobs, map[string]any{"id": 10 + i, "name": fmt.Sprint("job", i), "status": "completed", "conclusion": "failure", "steps": []map[string]any{{"number": 1, "name": "Test", "status": "completed", "conclusion": "failure"}}})
	}
	b, _ := json.Marshal(map[string]any{"jobs": jobs, "total_count": len(jobs)})
	a["repos/octo/app/actions/runs/1/attempts/1/jobs?per_page=100&page=1"] = string(b)
	raw := &concurrentRaw{}
	deps := fakeDeps("t")
	deps.NewClient = func(string) (ghapi.Getter, error) { return a, nil }
	deps.NewRaw = func(string) (fetch.Downloader, error) { return raw, nil }
	out, err := collectOutput(options{}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if raw.peak < 2 || raw.peak > 4 || raw.calls != 17 || len(out.Evidence) != 1 || out.Evidence[0].Evidence.Coverage != "full" {
		t.Fatalf("peak=%d calls=%d out=%+v", raw.peak, raw.calls, out)
	}
}
