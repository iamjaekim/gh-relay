package evidence

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/iamjaekim/gh-relay/internal/model"
)

var (
	reAnchor     = regexp.MustCompile(`^##\[error\]Process completed with exit code \d+\.?$`)
	reAnnotation = regexp.MustCompile(`^##\[error\](.+)$`)
	reAnalyzer   = regexp.MustCompile(`^(error|warning|info) • (.+) • (\S+:\d+:\d+) • (\w+)`)
	reDartE      = regexp.MustCompile(`^E (\S.*)$`)
	// Compiler-style diagnostics: tsc, gcc/clang, go, rustc-like "path:line: error".
	reCompiler   = regexp.MustCompile(`^(\S+\(\d+,\d+\): error [A-Z]+\d+: |\S+:\d+:\d+ - error [A-Z]+\d+: |\S+:\d+(:\d+)?: (fatal )?error: )`)
	reException  = regexp.MustCompile(`^(\[cause\]: )?((?:[A-Z][A-Za-z0-9_.]*)?(?:Error|Exception))(: | \[)`)
	reLowerError = regexp.MustCompile(`^(error|fatal|panic)(\[[^\]]*\])?: \S`)
	reNpm        = regexp.MustCompile(`^npm (ERR!|error) \S`)
	reJestSuite  = regexp.MustCompile(`^FAIL (\S+)`)
	reJestCase   = regexp.MustCompile(`^● (.+)$`)
	rePytest     = regexp.MustCompile(`^FAILED \S+::\S+`)
	// go test
	reGoAssert  = regexp.MustCompile(`^\S+_test\.go:\d+: \S`)
	reGoFail    = regexp.MustCompile(`^--- FAIL: \S+`)
	reGoPkgFail = regexp.MustCompile(`^FAIL\s+\S+\s+[\d.]+s$`)
	// Lines that report success or only restate the exit status.
	reTailNoise  = regexp.MustCompile(`^((ok|\?)\s+\S+\s.*|FAIL|PASS|make: \*\*\* .*Error \d+\.?)$`)
	reJestTotals = regexp.MustCompile(`^Tests:\s+(\d+) failed(?:, \d+ \w+)*, (\d+) total`)
	reIssues     = regexp.MustCompile(`^\d+ issues? found`)
	reSolving    = regexp.MustCompile(`version solving failed\.?$`)
	reHint       = regexp.MustCompile(`^(\* )?(Try |Hint: |hint: |Did you mean|You can try )`)
	reReference  = regexp.MustCompile(`^(For more information see|For details, see|See https?://|Note: )`)
	reURL        = regexp.MustCompile(`https?://\S+`)
	reStack      = regexp.MustCompile(`^at \S`)
	reSpecific   = regexp.MustCompile("`[^`]+`|'[^']+'|\"[^\"]+\"|\\S+\\.[A-Za-z]{1,5}:\\d+|\\b[A-Z]{2,}\\d{3,}\\b|\\S+/\\S+\\.[A-Za-z]{1,5}\\b")
	reGeneric    = regexp.MustCompile(`(?i)^(failed to update packages\.?|retrieving dependencies failed\.?|one or more .*(failed|cancelled).*|.*exited with (code|status) \d+\.?|.*command failed with exit code \d+.*|error: the updater encountered one or more errors\.?|error: process completed with exit code \d+\.?|.*\b(did not succeed|were not successful|required jobs? (failed|did not \w+))\b.*)$`)
	reNumber     = regexp.MustCompile(`\d+(\.\d+)?`)
	reQuoted     = regexp.MustCompile("`[^`]*`")
	reHex        = regexp.MustCompile(`\b[0-9a-f]{12,}\b`)
	// CMake reports errors as a block: "CMake Error:" or "CMake Error at f:N (cmd):"
	// followed by indented lines. The explanation often follows "failed with:".
	reCMakeError = regexp.MustCompile(`^CMake Error( at \S+:\d+ \([^)]*\))?:\s*(.*)$`)
	reCMakeEnd   = regexp.MustCompile(`^(CMake (Error|Warning)|CMake Generate step failed)`)
	// CMake status lines can interleave with an error block (stdout vs stderr).
	reCMakeStatus = regexp.MustCompile(`^-- `)
)

// rootCodes are analyzer codes that usually cause many follow-on errors.
var rootCodes = map[string]bool{"uri_does_not_exist": true, "uri_has_not_been_generated": true, "part_of_non_part": true}

var rootPhrases = regexp.MustCompile(`(?i)(cannot find module|module not found|no such file or directory|modulenotfounderror|importerror|cannot find package|target of uri doesn't exist)`)

// signature normalizes a line for grouping: numbers, durations, hashes and
// backtick-quoted identifiers are replaced, words are kept.
func signature(s string) string {
	s = reHex.ReplaceAllString(s, "H")
	s = reQuoted.ReplaceAllString(s, "`X`")
	s = reNumber.ReplaceAllString(s, "N")
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

type scan struct {
	lines      []string
	cands      []*model.Candidate
	hints      []string
	external   []string
	anchor     int // index of the exit-code line, or len(lines)
	firstSuite int // first jest FAIL line, or -1
	failed     int
	total      int
	summary    *model.Candidate
	severity   map[string]int // analyzer severities seen
}

// extract finds candidates in one log.
func extract(lg model.Log) *scan {
	s := &scan{lines: lg.Lines, anchor: len(lg.Lines), firstSuite: -1, severity: map[string]int{}}
	inPreamble := false
	skip := make([]bool, len(lg.Lines))
	for i, raw := range lg.Lines {
		t := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(t, "##[group]Run "):
			inPreamble = true
			skip[i] = true
			continue
		case inPreamble:
			skip[i] = true
			if strings.HasPrefix(t, "##[endgroup]") {
				inPreamble = false
			}
			continue
		}
		if reAnchor.MatchString(t) {
			s.anchor = i
			skip[i] = true
		}
	}
	seen := map[string]*model.Candidate{}
	add := func(i int, kind string, score int, text string) *model.Candidate {
		sig := signature(text)
		if c, ok := seen[sig]; ok {
			c.Count++
			return nil
		}
		c := &model.Candidate{JobID: lg.JobID, Step: lg.Step, Source: lg.Source, Line: i + 1, Text: text, Kind: kind, Score: score, Count: 1, Signature: sig, Reasons: []string{}}
		seen[sig] = c
		s.cands = append(s.cands, c)
		return c
	}
	for i, raw := range lg.Lines {
		if skip[i] || i > s.anchor {
			continue
		}
		t := strings.TrimSpace(raw)
		if t == "" || reStack.MatchString(t) {
			continue
		}
		if reHint.MatchString(t) {
			s.hints = append(s.hints, t)
			continue
		}
		if reReference.MatchString(t) {
			if strings.HasPrefix(t, "For more information see") {
				if u := reURL.FindString(t); u != "" {
					s.external = append(s.external, u)
				}
			}
			continue
		}
		if m := reAnalyzer.FindStringSubmatch(t); m != nil {
			s.severity[m[1]]++
			if m[1] == "error" {
				if c := add(i, "diagnostic", 90, t); c != nil && rootCodes[m[4]] {
					c.Score += 15
					c.Heuristic = true
					c.Reasons = append(c.Reasons, "missing file or generated code usually causes the other errors")
				}
			}
			continue
		}
		if m := reJestTotals.FindStringSubmatch(t); m != nil {
			s.failed, _ = strconv.Atoi(m[1])
			s.total, _ = strconv.Atoi(m[2])
			s.summary = &model.Candidate{JobID: lg.JobID, Step: lg.Step, Source: lg.Source, Line: i + 1, Text: t, Kind: "summary", Count: 1, Reasons: []string{}}
			continue
		}
		if reIssues.MatchString(t) {
			s.summary = &model.Candidate{JobID: lg.JobID, Step: lg.Step, Source: lg.Source, Line: i + 1, Text: t, Kind: "summary", Count: 1, Reasons: []string{}}
			continue
		}
		if m := reCMakeError.FindStringSubmatch(t); m != nil {
			msg, block := cmakeBlock(lg.Lines, i, m[2])
			if c := add(i, "tool_error", 85, msg); c != nil {
				c.Context = block
			}
			continue
		}
		switch {
		case reCompiler.MatchString(t):
			add(i, "diagnostic", 90, t)
		case reAnnotation.MatchString(t):
			add(i, "annotation", 75, reAnnotation.FindStringSubmatch(t)[1])
		case reSolving.MatchString(t):
			if c := add(i, "conclusion", 80, t); c != nil {
				c.Context = paragraph(lg.Lines, i)
			}
		case reDartE.MatchString(t):
			add(i, "tool_error", 70, t)
		case reException.MatchString(t):
			score := 60
			if strings.HasPrefix(t, "[cause]: ") {
				score = 55
			}
			add(i, "exception", score, t)
		case reLowerError.MatchString(t), reNpm.MatchString(t):
			add(i, "error", 65, t)
		case reGoAssert.MatchString(t):
			add(i, "assertion", 80, t)
		case reGoFail.MatchString(t):
			add(i, "test_case", 50, t)
		case reGoPkgFail.MatchString(t):
			add(i, "test_suite", 40, t)
		case rePytest.MatchString(t):
			add(i, "test_case", 50, t)
		case reJestSuite.MatchString(t):
			if s.firstSuite < 0 {
				s.firstSuite = i
			}
			add(i, "test_suite", 40, t)
		case reJestCase.MatchString(t):
			add(i, "test_case", 35, t)
		}
	}
	// The few lines right before the exit code often carry the tool's own
	// message without any error keyword.
	if s.anchor < len(lg.Lines) {
		n := 0
		for i := s.anchor - 1; i >= 0 && n < 6; i-- {
			t := strings.TrimSpace(lg.Lines[i])
			if skip[i] || t == "" || reHint.MatchString(t) || reReference.MatchString(t) || reStack.MatchString(t) ||
				reAnalyzer.MatchString(t) || reIssues.MatchString(t) || reJestTotals.MatchString(t) || reTailNoise.MatchString(t) {
				continue
			}
			n++
			if strings.HasPrefix(t, "E ") && len(strings.TrimSpace(t)) <= 2 {
				continue
			}
			if _, ok := seen[signature(t)]; ok {
				continue
			}
			if pathDump(t) {
				add(i, "tail", 20, t)
				continue
			}
			add(i, "tail", 45, t)
		}
	}
	return s
}

// paragraph returns up to 6 non-empty lines ending at i, stopping at a blank line.
func paragraph(lines []string, i int) []string {
	var out []string
	for j := i; j >= 0 && len(out) < 6; j-- {
		t := strings.TrimSpace(lines[j])
		if t == "" {
			break
		}
		out = append([]string{t}, out...)
	}
	return out
}

// cmakeBlock returns a readable message for a CMake error block starting at i,
// preferring the text after "failed with:", plus up to 6 short context lines.
func cmakeBlock(lines []string, i int, inline string) (string, []string) {
	var block []string
	afterFailed, explanation := false, ""
	for j := i + 1; j < len(lines) && j <= i+40; j++ {
		t := strings.TrimSpace(lines[j])
		if reCMakeEnd.MatchString(t) || reAnchor.MatchString(t) {
			break
		}
		if t == "" || reCMakeStatus.MatchString(t) {
			continue
		}
		if t == "failed with:" {
			afterFailed = true
			continue
		}
		if afterFailed && explanation == "" {
			explanation = t
		}
		if len(block) < 6 {
			if len(t) > 160 {
				t = t[:157] + "..."
			}
			block = append(block, t)
		}
	}
	switch {
	case explanation != "":
		return "CMake Error: failed with: " + explanation, block
	case strings.TrimSpace(inline) != "":
		return "CMake Error: " + strings.TrimSpace(inline), block
	case len(block) > 0 && !pathDump(block[0]) && block[0] != "Running":
		return "CMake Error: " + block[0], block
	}
	return "CMake Error", block
}

// pathDump is a long command line or file list: context, not an explanation.
func pathDump(t string) bool {
	return len(t) > 240 && strings.Count(t, "/") > 12
}
