package cli

import (
	"fmt"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/iamjaekim/gh-relay/internal/evidence"
	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/model"
)

const tuiLogLimit = 12
const tuiLogWorkers = 4
const sessionCacheBytes = 16 << 20

type cachedRun struct {
	evidence model.Evidence
	data     model.RunData
	bytes    int
}

// tuiSession owns a bounded memory-only cache. Completed attempts with missing
// logs are NOT cached: expiring URLs, permissions and rate limits can recover.
// Running runs are always re-collected, and attempts have separate keys.
type tuiSession struct {
	opts  options
	deps  Deps
	mu    sync.Mutex
	cache map[string]cachedRun
	order []string
	bytes int
}

func newTUISession(opts options, deps Deps) *tuiSession {
	return &tuiSession{opts: opts, deps: deps, cache: map[string]cachedRun{}}
}
func runKey(t model.Target, r model.Run) string {
	return fmt.Sprintf("%s/%s/%s/%d/%d/%s/%s", t.Host, t.Owner, t.Repo, r.ID, r.Attempt, r.Status, r.Conclusion)
}
func (s *tuiSession) cached(t model.Target, r model.Run) (model.RunData, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.cache[runKey(t, r)]
	return d.data, ok
}
func (s *tuiSession) collect(t model.Target, r model.Run) (model.RunData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := runKey(t, r)
	if d, ok := s.cache[key]; ok {
		return d.data, nil
	}
	api, err := s.deps.NewClient(t.Host)
	if err != nil {
		return model.RunData{}, err
	}
	raw, err := s.deps.NewRaw(t.Host)
	if err != nil {
		return model.RunData{}, err
	}
	f := &fetch.Fetcher{API: api, Raw: raw, Owner: t.Owner, Repo: t.Repo, Parallelism: tuiLogWorkers, MaxLogs: tuiLogLimit}
	d, err := f.Collect(r)
	if err != nil {
		return d, err
	}
	// Only fetch failure logs here. Successful-step tails are unnecessary
	// downloads on the critical path and never evidence of a failure.
	reusable := r.Status == "completed" && r.Attempt > 0
	size := 0
	for _, lg := range d.Logs {
		for _, line := range lg.Lines {
			size += len(line) + 16
		}
		if !lg.Complete {
			reusable = false
		}
	}
	for _, g := range d.Gaps {
		if !strings.Contains(g.Reason, "log fetch safety cap") {
			reusable = false
		}
	}
	for _, j := range d.Jobs {
		size += 256 + len(j.Name) + len(j.Steps)*128
		if j.Status != "completed" {
			reusable = false
		}
	}
	if reusable && size <= sessionCacheBytes {
		for len(s.order) > 0 && (len(s.order) >= 8 || s.bytes+size > sessionCacheBytes) {
			k := s.order[0]
			s.order = s.order[1:]
			s.bytes -= s.cache[k].bytes
			delete(s.cache, k)
		}
		s.cache[key] = cachedRun{data: d, bytes: size, evidence: evidence.Analyze(d)}
		s.order = append(s.order, key)
		s.bytes += size
	}
	return d, nil
}
func (s *tuiSession) addRun(d *tuiData, r model.Run, rd model.RunData, err error) {
	if err != nil {
		d.errors[r.ID] = err.Error()
		return
	}
	d.details[r.ID] = rd
	if r.Conclusion == "failure" || r.Conclusion == "timed_out" || r.Conclusion == "startup_failure" || len(rd.Logs) > 0 || len(rd.Gaps) > 0 {
		s.mu.Lock()
		cached, ok := s.cache[runKey(d.out.Target, r)]
		s.mu.Unlock()
		ev := cached.evidence
		if !ok {
			ev = evidence.Analyze(rd)
		}
		re := model.RunEvidence{RunID: r.ID, Workflow: r.Workflow, URL: r.URL, Jobs: rd.Jobs, Evidence: ev}
		// Replace, rather than duplicate, evidence for a refreshed run.
		for i, v := range d.out.Evidence {
			if v.RunID == r.ID {
				d.out.Evidence[i] = re
				return
			}
		}
		d.out.Evidence = append(d.out.Evidence, re)
	}
}
func (s *tuiSession) load(selectedID int64) snapshotMsg {
	if s.opts.demo {
		return demoSnapshot()
	}
	res, _, err := resolveOutput(s.opts, s.deps)
	if err != nil {
		return snapshotMsg{err: err}
	}
	d := tuiData{out: Output{SchemaVersion: SchemaVersion, Resolution: res, Evidence: []model.RunEvidence{}, Limits: []string{}}, details: map[int64]model.RunData{}, errors: map[int64]string{}}
	runs := orderRuns(res.Runs)
	if len(runs) == 0 {
		return snapshotMsg{data: d}
	}
	chosen := runs[0]
	for _, r := range runs {
		if r.ID == selectedID {
			chosen = r
		}
		if rd, ok := s.cached(res.Target, r); ok {
			s.addRun(&d, r, rd, nil)
		}
	}
	if _, ok := d.details[chosen.ID]; !ok {
		rd, e := s.collect(res.Target, chosen)
		s.addRun(&d, chosen, rd, e)
	}
	if len(runs) > 3 {
		d.out.Limits = append(d.out.Limits, "Other run details load on selection (up to 3 runs prefetched).")
	}
	return snapshotMsg{data: d}
}

type detailMsg struct {
	revision uint64
	target   model.Target
	run      model.Run
	data     model.RunData
	err      error
}

func sameTarget(a, b model.Target) bool {
	return a.Host == b.Host && a.Owner == b.Owner && a.Repo == b.Repo && a.SHA == b.SHA
}
func (m *tuiModel) nextDetail() tea.Cmd {
	if m.opts.demo || m.session == nil || m.loading || m.detailBusy {
		return nil
	}
	rs := m.runs()
	for _, r := range rs[:min(3, len(rs))] {
		if _, ok := m.data.details[r.ID]; ok {
			continue
		}
		if _, ok := m.data.errors[r.ID]; ok {
			continue
		}
		m.detailBusy = true
		t, s, rev := m.data.out.Target, m.session, m.revision
		return func() tea.Msg {
			d, e := s.collect(t, r)
			return detailMsg{revision: rev, target: t, run: r, data: d, err: e}
		}
	}
	return nil
}
func (m *tuiModel) applyDetail(x detailMsg) {
	if x.revision != m.revision || !sameTarget(x.target, m.data.out.Target) {
		return
	}
	for _, r := range m.data.out.Runs {
		if runKey(x.target, r) == runKey(x.target, x.run) {
			m.rememberJobFocus()
			m.session.addRun(&m.data, r, x.data, x.err)
			m.restoreJobFocus()
			m.seedLogs()
			return
		}
	}
}

// Retain the logs already downloaded for evidence, so enter does not fetch
// them again. Invalidate by attempt and state, not merely by run ID.
func (m *tuiModel) seedLogs() {
	valid := map[int64]bool{}
	for _, r := range m.data.out.Runs {
		valid[r.ID] = true
		d, ok := m.data.details[r.ID]
		if !ok {
			delete(m.logs, r.ID)
			continue
		}
		if len(d.Logs) > 0 || len(d.Gaps) > 0 {
			if old := m.logs[r.ID]; old != nil && r.Status == "completed" && old.attempt == r.Attempt && old.status == r.Status && len(d.Logs) > 0 && len(old.sourceLogs) == len(d.Logs) && &old.sourceLogs[0] == &d.Logs[0] {
				continue
			}
			set := buildLogSet(d)
			set.sourceLogs = d.Logs
			if old := m.logs[r.ID]; old != nil && old.attempt == r.Attempt && old.status == r.Status {
				set.attempts = old.attempts
				set.compared = old.compared
			}
			set.attempt = r.Attempt
			set.status = r.Status
			m.logs[r.ID] = set
		} else {
			delete(m.logs, r.ID)
		}
	}
	if m.lv != nil {
		m.clampLog()
		if m.lv.query != "" {
			m.refreshMatches()
		}
	}
	for id := range m.logs {
		if !valid[id] {
			delete(m.logs, id)
		}
	}
}
