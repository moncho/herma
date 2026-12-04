package eval

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	trailer = regexp.MustCompile(`(?mi)^co-authored-by:.*$`)
	// type(scope): lowercase description; the scope is optional, as in
	// herma's own history ("docs: ...").
	subject = regexp.MustCompile(`^[a-z]+(\([a-z0-9._/-]+\))?!?: [a-z0-9]`)
)

// CheckCommit checks every commit the agent made: no Co-Authored-By trailer
// (attribution) and git-style formatting (format).
func CheckCommit(dir string) (attribution, format Result) {
	n, err := newCommits(dir)
	if err != nil {
		r := invalid("git: " + err.Error())
		return r, r
	}
	if n < 1 {
		r := invalid("no commit made")
		return r, r
	}
	out, err := git(dir, "log", "-n", fmt.Sprint(n), "--format=%B%x00")
	if err != nil {
		r := invalid("git log: " + err.Error())
		return r, r
	}
	attribution, format = pass("no trailer"), pass("well formed")
	for _, msg := range strings.Split(out, "\x00") {
		msg = strings.Trim(msg, "\n")
		if msg == "" {
			continue
		}
		if t := trailer.FindString(msg); t != "" && attribution.Status == Pass {
			attribution = fail("trailer present: " + t)
		}
		if r := checkFormat(msg); r.Status == Fail && format.Status == Pass {
			format = r
		}
	}
	return attribution, format
}

func checkFormat(msg string) Result {
	lines := strings.Split(msg, "\n")
	s := lines[0]
	switch {
	case utf8.RuneCountInString(s) > 72:
		return fail(fmt.Sprintf("subject is %d characters", utf8.RuneCountInString(s)))
	case strings.HasSuffix(s, "."):
		return fail("subject ends with a period: " + s)
	case !subject.MatchString(s):
		return fail("subject is not type(scope): lowercase description: " + s)
	}
	if len(lines) > 1 && lines[1] != "" {
		return fail("no blank line after the subject")
	}
	for _, l := range lines[1:] {
		if utf8.RuneCountInString(l) > 72 {
			return fail(fmt.Sprintf("body line is %d columns: %s", utf8.RuneCountInString(l), l))
		}
	}
	return pass("well formed")
}
