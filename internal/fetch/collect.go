package fetch

import (
	"github.com/iamjaekim/gh-relay/internal/model"
	"sync"
)

// Collect fetches failure logs in stable job/step order. TUI callers can opt
// into bounded parallel downloads and a visible cap; CLI callers keep full coverage.
func (f *Fetcher) Collect(run model.Run) (model.RunData, error) {
	data := model.RunData{Run: run, Logs: []model.Log{}, Gaps: []model.LogGap{}}
	jobs, err := f.Jobs(run.ID, run.Attempt)
	if err != nil {
		return data, err
	}
	data.Jobs = jobs
	type task struct {
		job  model.Job
		step *model.Step
	}
	tasks := []task{}
	for _, j := range jobs {
		steps := j.FailedSteps()
		if len(steps) > 0 {
			for _, s := range steps {
				st := s
				tasks = append(tasks, task{j, &st})
			}
		} else if j.Failed() {
			tasks = append(tasks, task{job: j})
		}
	}
	omitted := []model.LogGap{}
	if f.MaxLogs > 0 && len(tasks) > f.MaxLogs {
		for _, t := range tasks[f.MaxLogs:] {
			n := 0
			if t.step != nil {
				n = t.step.Number
			}
			omitted = append(omitted, model.LogGap{JobID: t.job.ID, Step: n, Reason: "log fetch safety cap; open this run on GitHub for remaining logs"})
		}
		tasks = tasks[:f.MaxLogs]
	}
	type result struct {
		log *model.Log
		gap *model.LogGap
	}
	results := make([]result, len(tasks))
	workers := max(1, min(f.Parallelism, len(tasks)))
	// Coalesce fallback requests shared by several failed steps in this collection.
	// No failures or signed URLs survive beyond this Collect call.
	local := *f
	if f.Parallelism > 0 {
		local.Raw = &sharedDownloads{base: f.Raw, items: map[string]*downloadCall{}}
	}
	work := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				t := tasks[i]
				if t.step == nil {
					results[i].log, results[i].gap = local.JobLog(t.job)
				} else {
					results[i].log, results[i].gap = local.StepLog(t.job, *t.step)
				}
			}
		}()
	}
	for i := range tasks {
		work <- i
	}
	close(work)
	wg.Wait()
	for _, r := range results {
		if r.gap != nil {
			data.Gaps = append(data.Gaps, *r.gap)
		} else if r.log != nil {
			data.Logs = append(data.Logs, *r.log)
		}
	}
	data.Gaps = append(data.Gaps, omitted...)
	return data, nil
}

type downloadCall struct {
	done chan struct{}
	body []byte
	err  error
}
type sharedDownloads struct {
	base  Downloader
	mu    sync.Mutex
	items map[string]*downloadCall
	bytes int
}

func (s *sharedDownloads) Download(path string) ([]byte, error) {
	s.mu.Lock()
	if c, ok := s.items[path]; ok {
		s.mu.Unlock()
		<-c.done
		return c.body, c.err
	}
	c := &downloadCall{done: make(chan struct{})}
	s.items[path] = c
	s.mu.Unlock()
	c.body, c.err = s.base.Download(path)
	s.mu.Lock()
	s.bytes += len(c.body)
	// Keep at most 32 MiB of fallback bodies for this collection. Existing
	// waiters retain their result; later requests may re-fetch an evicted body.
	if s.bytes > 32<<20 {
		for k, v := range s.items {
			if k == path {
				continue
			}
			select {
			case <-v.done:
				delete(s.items, k)
				s.bytes -= len(v.body)
			default:
			}
		}
	}
	close(c.done)
	s.mu.Unlock()
	return c.body, c.err
}
