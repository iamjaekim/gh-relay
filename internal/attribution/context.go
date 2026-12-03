package attribution

import (
	"github.com/iamjaekim/gh-relay/internal/model"
	"regexp"
	"strings"
)

// Extract path-like tokens from direct failure evidence. Only match entire
// repo-relative paths (or an unambiguous suffix of an absolute path). Basename
// guesses and ambiguous suffixes do not count. Matches are context, not cause.
var pathToken = regexp.MustCompile(`[\p{L}\p{N}_./\\-]+`)

func evidenceFiles(job string, ev model.Evidence, files []string, filesComplete bool) []string {
	var texts []string
	if ev.Primary != nil && ev.Primary.Job == job {
		texts = append(texts, ev.Primary.Text)
		texts = append(texts, ev.Primary.Context...)
	}
	for _, c := range ev.Supporting {
		if c.Job == job {
			texts = append(texts, c.Text)
			texts = append(texts, c.Context...)
		}
	}
	seen := map[string]bool{}
	for _, text := range texts {
		for _, token := range pathToken.FindAllString(text, -1) {
			token = strings.ReplaceAll(token, `\`, `/`)
			var hits []string
			for _, file := range files {
				if file == "" || strings.Contains(file, "\\") || strings.HasPrefix(file, "/") || strings.Contains(file, "../") {
					continue
				}
				if token == file || (filesComplete && strings.HasPrefix(token, "/") && strings.HasSuffix(token, "/"+file)) {
					hits = append(hits, file)
				}
			}
			if len(hits) == 1 {
				seen[hits[0]] = true
			}
		}
	}
	out := []string{}
	for _, f := range files {
		if seen[f] {
			out = append(out, f)
			delete(seen, f)
		}
	}
	return out
}

// baseUnverified counts commit SHAs whose matching job was not verified in the
// bounded scan. A nil result means the count could not be determined, not zero.
func baseUnverified(baseline, base, status, mergeBase string, ahead, total int, commits []string, verified map[string]bool) (*int, string) {
	if baseline == "" || base == "" {
		return nil, "relevant base or executed baseline is unavailable"
	}
	if strings.EqualFold(baseline, base) {
		n := 0
		return &n, ""
	}
	if status != "ahead" || !strings.EqualFold(baseline, mergeBase) || ahead != total || total != len(commits) {
		return nil, "base-only commit comparison is incomplete or not ancestral"
	}
	count := 0
	seen := map[string]bool{}
	for _, sha := range commits {
		k := strings.ToLower(sha)
		if k == "" || seen[k] {
			return nil, "base-only commit comparison is ambiguous"
		}
		seen[k] = true
		if !verified[k] {
			count++
		}
	}
	return &count, ""
}
