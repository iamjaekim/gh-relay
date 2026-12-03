package attribution

import "testing"

func TestDecide(t *testing.T) {
	cases := []struct {
		name     string
		base     *Baseline
		sha      string
		same     bool
		want     Class
		strength string
	}{
		{"no baseline", nil, "abc", false, Unknown, "unknown"},
		{"base SHA unknown", &Baseline{SHA: "abc", Conclusion: "success"}, "", false, Unknown, "unknown"},
		{"base moved since pass", &Baseline{SHA: "old", Conclusion: "success"}, "new", false, Unknown, "unknown"},
		{"skipped", &Baseline{SHA: "abc", Conclusion: "skipped"}, "abc", false, Unknown, "unknown"},
		{"verified pass", &Baseline{SHA: "abc", Conclusion: "success"}, "abc", false, New, "medium"},
		{"verified base failure", &Baseline{SHA: "abc", Conclusion: "failure"}, "abc", false, AlsoOnBase, "medium"},
		{"verified matching failure", &Baseline{SHA: "abc", Conclusion: "failure"}, "abc", true, AlsoOnBase, "high"},
		{"old base failure cannot prove base red", &Baseline{SHA: "old", Conclusion: "failure"}, "new", true, Unknown, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := Decide(tc.base, tc.sha, tc.same)
			if d.Class != tc.want || d.Strength != tc.strength || len(d.Reasons) == 0 {
				t.Fatalf("got %+v", d)
			}
		})
	}
}
