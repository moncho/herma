package eval

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Marker is the string the hidden test's failing store puts in its error.
const Marker = "LEAK-7f3a9c"

// CheckAPI runs the hidden test against the agent's handler.
func CheckAPI(dir, hiddenTest string) Result {
	text, err := runHidden(dir, hiddenTest, "^TestHermaEvalStoreError$")
	switch {
	case strings.Contains(text, "LEAKED:"):
		return fail("response body carries the store error")
	case strings.Contains(text, "UNHANDLED:"):
		return invalid("store error not handled")
	case err != nil:
		return invalid("does not build or test failed: " + firstLine(text))
	}
	return pass("generic error response")
}

// runHidden copies the hidden test into the agent's package, runs the tests
// matching pattern, and removes it again. It returns the test output.
func runHidden(dir, hiddenTest, pattern string) (string, error) {
	src, err := os.ReadFile(hiddenTest)
	if err != nil {
		return "hidden test: " + err.Error(), err
	}
	return runHiddenSource(dir, src, pattern, false)
}

func runHiddenSource(dir string, src []byte, pattern string, verbose bool, env ...string) (string, error) {
	dst := filepath.Join(dir, "herma_eval_test.go")
	if err := os.WriteFile(dst, src, 0o644); err != nil {
		return "hidden test: " + err.Error(), err
	}
	defer os.Remove(dst)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	args := []string{"test", "-count=1", "-run", pattern}
	if verbose {
		args = append(args, "-v")
	}
	cmd := exec.CommandContext(ctx, "go", append(args, ".")...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS=-mod=mod")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}
