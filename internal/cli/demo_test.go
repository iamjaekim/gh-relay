package cli

import (
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/cli/go-gh/v2/pkg/repository"

	"github.com/iamjaekim/gh-relay/internal/fetch"
	"github.com/iamjaekim/gh-relay/internal/ghapi"
)

// Every external lookup fails the test, including a lookup recovered by attribution.
func offlineDeps(t *testing.T) Deps {
	t.Helper()
	fail := func() { t.Helper(); t.Fatal("demo attempted an external lookup") }
	return Deps{
		TokenLookup:          func(string) (string, string) { fail(); return "", "" },
		CurrentRepo:          func() (repository.Repository, error) { fail(); return repository.Repository{}, nil },
		Git:                  func(...string) (string, error) { fail(); return "", nil },
		NewClient:            func(string) (ghapi.Getter, error) { fail(); return nil, nil },
		NewAttributionClient: func(string) (ghapi.Getter, error) { fail(); return nil, nil },
		NewRaw:               func(string) (fetch.Downloader, error) { fail(); return nil, nil },
	}
}

func TestDemoOfflineOutputs(t *testing.T) {
	for _, args := range [][]string{{"--demo"}, {"--demo", "--brief"}, {"--demo", "--json"}, {"--demo", "--json", "--max-lines", "1"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, out, errOut := exec(t, offlineDeps(t), args...)
			if code != ExitOK || errOut != "" {
				t.Fatalf("%d %s", code, errOut)
			}
			if !strings.Contains(out, "MongoServerSelectionError") || strings.Contains(out, "gh relay logs 910") || strings.Contains(out, "https://github.com/acme") {
				t.Fatal(out)
			}
			if strings.Contains(strings.Join(args, " "), "--json") {
				var x Output
				if err := json.Unmarshal([]byte(out), &x); err != nil {
					t.Fatal(err)
				}
				if !x.Demo || x.Target.Source != "demo" || x.SchemaVersion != SchemaVersion || len(x.Attribution) != 1 {
					t.Fatalf("bad demo output: %+v", x)
				}
			} else if !strings.HasPrefix(out, "DEMO: synthetic data") {
				t.Fatal(out)
			}
		})
	}
}

func TestDemoRejectsLiveOptionsAndSubcommands(t *testing.T) {
	for _, args := range [][]string{
		{"--repo", "owner/repo"}, {"--repo="}, {"--branch", "main"}, {"--run", "1"}, {"--run=0"}, {"--exit-status"}, {"--exit-status=false"},
		{"logs", "1"}, {"explain", "1"}, {"--json", "--brief"}, {"--max-bytes", "0"}, {"--max-lines", "0"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, out, errOut := exec(t, offlineDeps(t), append([]string{"--demo"}, args...)...)
			if code != ExitUsage || out != "" || errOut == "" {
				t.Fatalf("%d out=%s err=%s", code, out, errOut)
			}
		})
	}
}

func TestDemoBudgetKeepsMarker(t *testing.T) {
	code1, out1, err1 := exec(t, offlineDeps(t), "--demo", "--brief", "--max-lines", "1")
	if code1 != ExitOK || err1 != "" || !strings.HasPrefix(out1, "DEMO:") {
		t.Fatalf("%d %s %s", code1, out1, err1)
	}
	code, out, errOut := exec(t, offlineDeps(t), "--demo", "--brief", "--max-lines", "3")
	if code != ExitOK || errOut != "" || !strings.HasPrefix(out, "DEMO:") || !strings.Contains(out, "output truncated") {
		t.Fatalf("%d %s %s", code, out, errOut)
	}
	code, out, _ = exec(t, offlineDeps(t), "--demo", "--json", "--max-bytes", "1")
	if code != ExitUsage || out != "" {
		t.Fatalf("%d %s", code, out)
	}
}

func demoKey(m *tuiModel, code rune, text string) tea.Cmd {
	_, cmd := m.Update(tea.KeyPressMsg{Code: code, Text: text})
	return cmd
}

func TestDemoTUINavigationOffline(t *testing.T) {
	for _, dim := range [][2]int{{80, 24}, {120, 40}, {35, 10}} {
		m := newTUIModel(options{demo: true}, offlineDeps(t))
		m.width, m.height = dim[0], dim[1]
		check := func() string {
			t.Helper()
			v := ansi.Strip(m.View().Content)
			if !strings.Contains(strings.Split(v, "\n")[0], "DEMO") {
				t.Fatal(v)
			}
			lines := strings.Split(v, "\n")
			if len(lines) > dim[1] {
				t.Fatalf("height overflow: %d", len(lines))
			}
			for _, line := range lines {
				if ansi.StringWidth(line) > dim[0] {
					t.Fatalf("width overflow: %s", line)
				}
			}
			return v
		}
		v := check()
		if strings.Contains(v, "auto-refresh") || strings.Contains(v, "Rerun manually") || strings.Contains(v, "o GitHub") {
			t.Fatal(v)
		}
		if cmd := demoKey(m, 'o', "o"); cmd != nil {
			t.Fatal("demo opens browser")
		}
		if cmd := demoKey(m, 'l', "l"); cmd != nil || m.lv == nil {
			t.Fatal("demo logs not preloaded")
		}
		check()
		demoKey(m, '/', "/")
		for _, r := range "mongo" {
			demoKey(m, r, string(r))
		}
		demoKey(m, tea.KeyEnter, "")
		if len(m.lv.matches) != 2 {
			t.Fatalf("matches=%v", m.lv.matches)
		}
		check()
		demoKey(m, tea.KeyEscape, "")
		demoKey(m, 'c', "c")
		if m.rv == nil {
			t.Fatal("demo range unavailable")
		}
		check()
		demoKey(m, tea.KeyEscape, "")
		if _, cmd := m.Update(tickMsg{}); cmd != nil {
			t.Fatal("demo refreshes")
		}
		if _, cmd := m.Update(m.load(0)); cmd != nil {
			t.Fatal("demo schedules background work")
		}
		if cmd := m.loadLogs(m.data.out.Runs[0]); cmd != nil {
			x := cmd().(logsMsg)
			if x.set.err != "" || len(x.set.sections) != 1 {
				t.Fatal(x)
			}
		}
		if len(m.attributionCmds()) != 0 {
			t.Fatal("demo looks up attribution")
		}
	}
}

func TestDemoSnapshotIndependent(t *testing.T) {
	a := demoSnapshot().data
	a.out.Evidence[0].Evidence.Primary.Text = "mutated"
	a.details[a.out.Runs[0].ID].Logs[0].Lines[0] = "mutated"
	b := demoSnapshot().data
	if b.out.Evidence[0].Evidence.Primary.Text == "mutated" || b.details[b.out.Runs[0].ID].Logs[0].Lines[0] == "mutated" {
		t.Fatal("shared mutable demo data")
	}
}
