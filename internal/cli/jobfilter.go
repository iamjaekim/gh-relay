package cli

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/iamjaekim/gh-relay/internal/model"
)

type jobMode uint8

const (
	jobsAuto jobMode = iota
	jobsAll
	jobsFailed
)
const maxJobQuery = 256

type jobViewState struct {
	mode      jobMode
	query     string
	focusedID int64
}

func jobViewKey(t model.Target, r model.Run) string {
	return fmt.Sprintf("%s/%s/%s/%d/%d", t.Host, t.Owner, t.Repo, r.ID, r.Attempt)
}
func (m *tuiModel) jobView() *jobViewState {
	rs := m.runs()
	if m.selected >= len(rs) {
		return nil
	}
	if m.jobViews == nil {
		m.jobViews = map[string]*jobViewState{}
	}
	k := jobViewKey(m.data.out.Target, rs[m.selected])
	v := m.jobViews[k]
	if v == nil {
		v = &jobViewState{}
		m.jobViews[k] = v
	}
	return v
}

// A failed step can already exist while its job is still running.
func failedJob(j model.Job) bool {
	return j.Conclusion == "failure" || j.Conclusion == "timed_out" || j.Conclusion == "startup_failure" || len(j.FailedSteps()) > 0
}
func (m *tuiModel) failedOnly() bool {
	v := m.jobView()
	if v == nil {
		return false
	}
	if v.mode != jobsAuto {
		return v.mode == jobsFailed
	}
	for _, j := range m.allJobs() {
		if failedJob(j) {
			return true
		}
	}
	return false
}
func (m *tuiModel) focusJobs() []model.Job {
	jobs := m.allJobs()
	v := m.jobView()
	if v == nil {
		return jobs
	}
	failed := m.failedOnly()
	q := strings.ToLower(strings.TrimSpace(v.query))
	out := make([]model.Job, 0, len(jobs))
	for _, j := range jobs {
		if failed && !failedJob(j) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(j.Name), q) {
			continue
		}
		out = append(out, j)
	}
	return out
}
func (m *tuiModel) rememberJobFocus() {
	v := m.jobView()
	if v == nil {
		return
	}
	js := m.focusJobs()
	if m.focus >= 0 && m.focus < len(js) {
		v.focusedID = js[m.focus].ID
	}
}
func (m *tuiModel) restoreJobFocus() {
	v := m.jobView()
	js := m.focusJobs()
	m.focus = 0
	if v == nil {
		return
	}
	// On first load, Enter should open the suggested failure's job. Once
	// the user has chosen a job, preserve their selection across refreshes.
	if v.focusedID == 0 {
		rs := m.runs()
		if m.selected < len(rs) {
			if p := m.primaryFor(rs[m.selected].ID); p != nil && p.JobID != 0 {
				for i, j := range js {
					if j.ID == p.JobID {
						m.focus = i
						v.focusedID = j.ID
						return
					}
				}
			}
		}
	}
	for i, j := range js {
		if j.ID == v.focusedID {
			m.focus = i
			return
		}
	}
	if len(js) > 0 {
		v.focusedID = js[0].ID
	}
}
func (m *tuiModel) toggleJobFilter() {
	v := m.jobView()
	if v == nil {
		return
	}
	m.rememberJobFocus()
	if m.failedOnly() {
		v.mode = jobsAll
	} else {
		v.mode = jobsFailed
	}
	m.restoreJobFocus()
	m.scroll = 0
	m.followFocus = true
}
func (m *tuiModel) changeJobQuery(q string) {
	v := m.jobView()
	if v == nil {
		return
	}
	m.rememberJobFocus()
	v.query = q
	m.restoreJobFocus()
	m.scroll = 0
	m.followFocus = true
}
func (m *tuiModel) appendJobQuery(text string) {
	v := m.jobView()
	if v == nil {
		return
	}
	runes := []rune(v.query)
	for _, r := range text {
		if len(runes) >= maxJobQuery {
			break
		}
		if unicode.IsPrint(r) {
			runes = append(runes, r)
		}
	}
	m.changeJobQuery(string(runes))
}
func (m *tuiModel) updateJobSearch(x tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	v := m.jobView()
	if v == nil {
		m.jobSearch = false
		return m, nil
	}
	switch x.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.changeJobQuery(m.jobQueryBefore)
		m.jobSearch = false
	case "enter":
		m.jobSearch = false
		m.followFocus = true
	case "ctrl+u":
		m.changeJobQuery("")
	case "backspace":
		r := []rune(v.query)
		if len(r) > 0 {
			m.changeJobQuery(string(r[:len(r)-1]))
		}
	case "up":
		m.moveFocus(-1)
	case "down":
		m.moveFocus(1)
	default:
		if x.Text != "" {
			m.appendJobQuery(x.Text)
		}
	}
	return m, nil
}
func (m *tuiModel) pruneJobViews() {
	keep := map[string]bool{}
	for _, r := range m.runs() {
		keep[jobViewKey(m.data.out.Target, r)] = true
	}
	for k := range m.jobViews {
		if !keep[k] {
			delete(m.jobViews, k)
		}
	}
	rs := m.runs()
	if m.jobSearch && (m.selected >= len(rs) || jobViewKey(m.data.out.Target, rs[m.selected]) != m.jobSearchKey) {
		m.jobSearch = false
	}
	if m.jobView() == nil {
		m.jobSearch = false
	}
}

// UI-only, local filtering: no API calls and no changes to the evidence/JSON.
func (m *tuiModel) jobFilterLabel() string {
	mode := "All"
	next := "Failed"
	if m.failedOnly() {
		mode = "Failed"
		next = "All"
	}
	return fmt.Sprintf("JOBS · %s · %d/%d · f %s · s Find", mode, len(m.focusJobs()), len(m.allJobs()), next)
}
