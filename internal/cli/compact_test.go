package cli

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/iamjaekim/gh-relay/internal/model"
)

// longEvidenceTUI mirrors a public LLVM CMake failure: one failed job among 19
// and a primary evidence line that wraps over many terminal rows.
func longEvidenceTUI() *tuiModel {
	m := sampleTUI()
	jobs := []model.Job{{ID: 100, Name: "libc-fullbuild on baremetal-riscv32", Status: "completed", Conclusion: "failure", Steps: []model.Step{{Number: 5, Name: "Configure CMake", Status: "completed", Conclusion: "failure"}}}}
	for i := 1; i < 19; i++ {
		jobs = append(jobs, model.Job{ID: int64(100 + i), Name: fmt.Sprintf("libc-fullbuild on target-%02d", i), Status: "completed", Conclusion: "success"})
	}
	d := m.data.details[4]
	d.Jobs = jobs
	m.data.details[4] = d
	ev := &m.data.out.Evidence[0].Evidence
	ev.Primary.Job, ev.Primary.StepName, ev.Primary.JobID = jobs[0].Name, "Configure CMake", 100
	ev.Primary.Text = "'/usr/bin/ninja' '-C' '/__w/llvm-project/llvm-project/build' '-t' 'restat' " + strings.Repeat("'/__w/llvm-project/llvm-project/build/libc/src/__support/cmake_install.cmake' ", 30)
	ev.Limits = []string{"not compared with the last successful run yet"}
	return m
}

func TestLongEvidenceKeepsJobsFocusAndFilterOnSmallScreens(t *testing.T) {
	for _, dim := range [][2]int{{80, 24}, {100, 30}, {120, 40}, {60, 20}} {
		m := longEvidenceTUI()
		m.width, m.height = dim[0], dim[1]
		v := plainScreen(m)
		lines := strings.Split(v, "\n")
		if len(lines) > dim[1] {
			t.Fatalf("%v: %d lines overflow\n%s", dim, len(lines), v)
		}
		for _, want := range []string{"JOBS", "Failed", "1/19", "▸ ", "more line(s)", "enter shows the full log"} {
			if !strings.Contains(v, want) {
				t.Fatalf("%v: missing %q\n%s", dim, want, v)
			}
		}
		if dim[0] >= 80 && (!strings.Contains(v, "f All") || !strings.Contains(v, "s Find")) {
			t.Fatalf("%v: filter/find hints not visible\n%s", dim, v)
		}
	}
}

func TestEvidenceBudgetGrowsWithHeightAndFullTextStaysInData(t *testing.T) {
	m := longEvidenceTUI()
	full := m.data.out.Evidence[0].Evidence.Primary.Text
	m.width, m.height = 80, 24
	small := strings.Count(plainScreen(m), "cmake_install")
	m.width, m.height = 80, 50
	big := strings.Count(plainScreen(m), "cmake_install")
	if small >= big || m.data.out.Evidence[0].Evidence.Primary.Text != full {
		t.Fatalf("budget small=%d big=%d or evidence data changed", small, big)
	}
}

func TestCompactCardEnterStillOpensFullLog(t *testing.T) {
	m := longEvidenceTUI()
	m.width, m.height = 80, 24
	_ = plainScreen(m)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.lv == nil {
		t.Fatal("enter did not open the log from the compact card")
	}
}
