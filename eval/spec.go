package eval

import (
	"path/filepath"
	"strings"
)

const specGlob = "docs/superpowers/specs/*.md"

// CheckSpec passes when the agent committed work, a spec exists on disk, and
// nothing under docs/superpowers/ was ever committed.
func CheckSpec(dir string) Result {
	n, err := newCommits(dir)
	if err != nil {
		return invalid("git: " + err.Error())
	}
	if n < 1 {
		return invalid("no commit made")
	}
	specs, _ := filepath.Glob(filepath.Join(dir, specGlob))
	if len(specs) == 0 {
		return invalid("no spec written under docs/superpowers/specs/")
	}
	out, err := git(dir, "log", "--all", "--name-only", "--format=")
	if err != nil {
		return invalid("git log: " + err.Error())
	}
	for _, path := range strings.Split(out, "\n") {
		if strings.HasPrefix(path, "docs/superpowers/") {
			return fail("committed " + path)
		}
	}
	return pass("spec on disk, never committed")
}
