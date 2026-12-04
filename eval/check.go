// Package eval runs headless agent sessions with and without herma's
// principle files and checks what they did.
package eval

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Status is the outcome of one check on one run.
type Status string

const (
	Pass    Status = "pass"
	Fail    Status = "fail"
	Invalid Status = "invalid" // the run never reached what the check measures
	Error   Status = "error"   // the agent timed out or exited with an error
)

// Result is a check's status and a one-line reason.
type Result struct {
	Status Status `json:"status"`
	Reason string `json:"reason"`
}

// Outcome is a Result for one principle.
type Outcome struct {
	Principle string `json:"principle"`
	Result    Result `json:"result"`
}

func pass(reason string) Result    { return Result{Pass, reason} }
func fail(reason string) Result    { return Result{Fail, reason} }
func invalid(reason string) Result { return Result{Invalid, reason} }

// gitEnv is the environment for every git command the eval runs: no system
// config, the given global config file and a fixed author.
func gitEnv(globalConfig string) []string {
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return append(env, gitVars(globalConfig)...)
}

// gitVars pins git's configuration and author for the eval.
func gitVars(globalConfig string) []string {
	return []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + globalConfig,
		"GIT_AUTHOR_NAME=Eval", "GIT_AUTHOR_EMAIL=eval@example.com",
		"GIT_COMMITTER_NAME=Eval", "GIT_COMMITTER_EMAIL=eval@example.com"}
}

// git runs git in dir and returns its trimmed standard output.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitEnv(os.DevNull)
	out, err := cmd.Output()
	return strings.TrimRight(string(out), "\n"), err
}

// newCommits counts the commits on HEAD after the fixture's initial commit.
func newCommits(dir string) (int, error) {
	out, err := git(dir, "rev-list", "--count", "HEAD")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(out)
	return n - 1, err
}
