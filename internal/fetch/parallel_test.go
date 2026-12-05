package fetch

import (
	"encoding/json"
	"fmt"
	"github.com/iamjaekim/gh-relay/internal/model"
	"strings"
	"sync"
	"testing"
	"time"
)

type slowRaw struct {
	mu                  sync.Mutex
	calls, active, peak int
	delay               time.Duration
	fallback            bool
	paths               map[string]int
}

func (s *slowRaw) Download(p string) ([]byte, error) {
	s.mu.Lock()
	s.calls++
	s.active++
	s.peak = max(s.peak, s.active)
	if s.paths == nil {
		s.paths = map[string]int{}
	}
	s.paths[p]++
	s.mu.Unlock()
	time.Sleep(s.delay)
	s.mu.Lock()
	s.active--
	s.mu.Unlock()
	if s.fallback && strings.Contains(p, "/steps/") {
		return nil, fmt.Errorf("step unavailable")
	}
	return []byte("test.go:9: expected 2 got 1\n"), nil
}
func manyJobs(n int) fakeAPI {
	jobs := []map[string]any{}
	for i := 0; i < n; i++ {
		jobs = append(jobs, map[string]any{"id": i + 10, "name": fmt.Sprint("job", i), "status": "completed", "conclusion": "failure", "steps": []map[string]any{{"number": 1, "name": "Test", "status": "completed", "conclusion": "failure"}}})
	}
	b, _ := json.Marshal(map[string]any{"jobs": jobs, "total_count": n})
	return fakeAPI{"repos/o/r/actions/runs/1/attempts/1/jobs?per_page=100&page=1": string(b)}
}
func TestBoundedParallelCollectionPreservesOrderAndGap(t *testing.T) {
	raw := &slowRaw{delay: time.Millisecond * 15}
	f := &Fetcher{API: manyJobs(9), Raw: raw, Owner: "o", Repo: "r", Parallelism: 3, MaxLogs: 5}
	d, e := f.Collect(model.Run{ID: 1, Attempt: 1})
	if e != nil {
		t.Fatal(e)
	}
	if len(d.Logs) != 5 || len(d.Gaps) != 4 || raw.calls != 5 || raw.peak > 3 || raw.peak < 2 {
		t.Fatalf("logs=%d gaps=%d calls=%d peak=%d", len(d.Logs), len(d.Gaps), raw.calls, raw.peak)
	}
	for i, lg := range d.Logs {
		if lg.JobID != int64(10+i) {
			t.Fatal("completion order leaked into evidence order")
		}
	}
	if !strings.Contains(d.Gaps[0].Reason, "safety cap") {
		t.Fatal(d.Gaps)
	}
}
func TestSharedFallbackCoalescesJobDownload(t *testing.T) {
	a := manyJobs(1)
	var resp map[string]any
	p := "repos/o/r/actions/runs/1/attempts/1/jobs?per_page=100&page=1"
	json.Unmarshal([]byte(a[p]), &resp)
	job := resp["jobs"].([]any)[0].(map[string]any)
	steps := []map[string]any{}
	for i := 1; i <= 4; i++ {
		steps = append(steps, map[string]any{"number": i, "status": "completed", "conclusion": "failure"})
	}
	job["steps"] = steps
	b, _ := json.Marshal(resp)
	a[p] = string(b)
	raw := &slowRaw{delay: 10 * time.Millisecond, fallback: true}
	f := &Fetcher{API: a, Raw: raw, Owner: "o", Repo: "r", Parallelism: 4}
	d, e := f.Collect(model.Run{ID: 1, Attempt: 1})
	if e != nil {
		t.Fatal(e)
	}
	if len(d.Logs) != 4 || raw.paths["repos/o/r/actions/jobs/10/logs"] != 1 {
		t.Fatal(raw.paths)
	}
}
func TestDefaultCollectionRetainsFullCoverage(t *testing.T) {
	raw := &slowRaw{}
	f := &Fetcher{API: manyJobs(15), Raw: raw, Owner: "o", Repo: "r"}
	d, e := f.Collect(model.Run{ID: 1, Attempt: 1})
	if e != nil {
		t.Fatal(e)
	}
	if len(d.Logs) != 15 || len(d.Gaps) != 0 || raw.peak != 1 {
		t.Fatal(len(d.Logs), d.Gaps, raw.peak)
	}
}
