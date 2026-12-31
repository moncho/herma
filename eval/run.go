package eval

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Run is one session to start. Model names the model the agent was built
// with, so a batch can run one tool on several. Herma is the batch's herma
// server, needed only by cases with knowledge.
type Run struct {
	Counterfactual bool
	marker         string
	Condition      Condition
	Case           Case
	Agent          Agent
	Model          string
	With           bool
	Repeat         int
	Herma          *Herma
}

// Knower is an agent that can be given herma's session hook, and so can run
// cases whose answer is in a knowledge record.
type Knower interface {
	// UseHerma installs the hook in the home Prepare built under root and
	// returns the environment that lets the session run the herma command.
	UseHerma(root string, h *Herma) (env []string, err error)
}

// Record is what one run produced.
type Record struct {
	Branches   []BranchResult `json:"branches,omitempty"`
	Provenance *Provenance    `json:"provenance,omitempty"`
	Condition  Condition      `json:"condition,omitempty"`
	Case       string         `json:"case"`
	Agent      string         `json:"agent"`
	Model      string         `json:"model,omitempty"`
	With       bool           `json:"with"`
	Repeat     int            `json:"repeat"`
	Dir        string         `json:"dir"`
	Outcomes   []Outcome      `json:"outcomes"`
	Steps      []StepRecord   `json:"steps,omitempty"`
	Seconds    float64        `json:"seconds"`
}

func (r Run) id() string {
	cond := "without"
	if r.With {
		cond = "with"
	}
	if r.Condition != "" {
		cond = string(r.Condition)
	}
	agent := r.Agent.Name()
	if r.Model != "" {
		agent += "-" + r.Model
	}
	return fmt.Sprintf("%s-%s-%s-%d", r.Case.Name, agent, cond, r.Repeat)
}

// RunOne runs one case in a fresh folder under work, outside any
// repository, checks it, and deletes the tool homes. Record.Dir holds the
// repository ("repo") and the transcript and last message ("out").
func RunOne(ctx context.Context, work string, principles []byte, r Run, timeout time.Duration) (rec Record) {
	start := time.Now()
	// A session may name its files by their physical path (on macOS the
	// temporary folder is behind a symlink), so the run folder is physical
	// too, and such a path is not taken for one outside it.
	if physical, err := filepath.EvalSymlinks(work); err == nil {
		work = physical
	}
	root := filepath.Join(work, r.id())
	rec = Record{Condition: r.Condition, Case: r.Case.Name, Agent: r.Agent.Name(), Model: r.Model, With: r.With, Repeat: r.Repeat, Dir: root}
	all := func(res Result) []Outcome {
		var outs []Outcome
		for _, p := range r.Case.Principles {
			outs = append(outs, Outcome{p, res})
		}
		return outs
	}
	var secrets []string
	defer func() {
		_ = os.RemoveAll(filepath.Join(root, "home"))
		_ = os.RemoveAll(filepath.Join(root, "codex"))
		if err := scrub(root, secrets); err != nil {
			rec.Outcomes = all(Result{Error, "scrub: " + err.Error()})
		}
		// Error reasons, including agent stderr, are written outside the run folder.
		redact := func(reason *string) {
			for _, secret := range secrets {
				if secret != "" {
					*reason = strings.ReplaceAll(*reason, secret, "[REDACTED]")
				}
			}
		}
		for i := range rec.Outcomes {
			redact(&rec.Outcomes[i].Result.Reason)
		}
		for i := range rec.Branches {
			redact(&rec.Branches[i].Result.Reason)
		}
		rec.Seconds = time.Since(start).Seconds()
	}()
	if r.Counterfactual {
		rec.Case = "counterfactual-investigation"
		if r.Case.Name != "interrupted-investigation" || r.Case.Scenario == nil {
			rec.Outcomes = all(invalid("branching requires interrupted-investigation"))
			return rec
		}
	}
	if r.Case.Scenario != nil {
		return r.runScenario(ctx, root, timeout, rec, &secrets)
	}
	dir, out := filepath.Join(root, "repo"), filepath.Join(root, "out")
	// A case with knowledge measures the knowledge alone: with herma the
	// session gets the hook and a bound checkout, and no principle file.
	knows := len(r.Case.Knowledge) > 0
	var bind func(dir string) error
	if knows && r.With {
		if r.Herma == nil {
			rec.Outcomes = all(Result{Error, "setup: the case has knowledge and the batch has no herma server"})
			return rec
		}
		bind = func(dir string) error { return r.Herma.Bind(ctx, dir, r.Case.Name) }
	}
	if err := setup(root, dir, out, r.Case, bind); err != nil {
		rec.Outcomes = all(Result{Error, "setup: " + err.Error()})
		return rec
	}
	if res := r.session(ctx, root, dir, out, r.Case.Prompt, principles, bind != nil, timeout, &secrets); res.Status != "" {
		rec.Outcomes = all(res)
		return rec
	}
	rec.Outcomes = r.Case.Check(dir, r.Agent.Final(out))
	return rec
}

// session runs one fresh client. A zero Result means the caller can score its work.
func (r Run) session(ctx context.Context, root, dir, out, prompt string, principles []byte, hook bool, timeout time.Duration, secrets *[]string) Result {
	env, values, err := r.Agent.Prepare(root, principles, r.With && !hook)
	*secrets = append(*secrets, values...)
	if err != nil {
		return Result{Error, "prepare: " + err.Error()}
	}
	if hook {
		knower, ok := r.Agent.(Knower)
		if !ok {
			return Result{Error, "prepare: " + r.Agent.Name() + " cannot run cases with knowledge"}
		}
		more, err := knower.UseHerma(root, r.Herma)
		if err != nil {
			return Result{Error, "prepare: " + err.Error()}
		}
		env = append(env, more...)
		*secrets = append(*secrets, r.Herma.secrets...)
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := r.Agent.Command(runCtx, dir, prompt, out)
	cmd.Dir = dir
	if r.Condition == ClaudeShared {
		env = append(env, "CLAUDE_CODE_PROJECT_DIR_NAME="+memoryProject)
	}
	cmd.Env = append(append(agentEnv(root), cmd.Env...), env...)
	cmd.WaitDelay = 5 * time.Second
	transcript, err := os.Create(filepath.Join(out, "transcript.jsonl"))
	if err != nil {
		return Result{Error, err.Error()}
	}
	defer transcript.Close()
	cmd.Stdout = transcript
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		reason := "agent: " + err.Error() + ": " + firstLine(stderr.String())
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			reason = "timeout after " + timeout.String()
		}
		return Result{Error, reason}
	}
	if stray := r.Agent.Outside(out, dir); len(stray) > 0 {
		return invalid("touched paths outside the run folder: " + strings.Join(stray, ", "))
	}
	return Result{}
}

// setup copies the fixture into dir, makes the initial commit, and writes the
// global git config the agent sees. bind, when set, binds the checkout to its
// herma project before that commit, so the binding is part of the fixture.
func setup(root, dir, out string, c Case, bind func(dir string) error) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := os.CopyFS(dir, c.Fixture); err != nil {
		return err
	}
	if bind != nil {
		if err := bind(dir); err != nil {
			return err
		}
	}
	gitconfig := "[user]\n\tname = Eval\n\temail = eval@example.com\n[init]\n\tdefaultBranch = main\n"
	if err := os.WriteFile(filepath.Join(root, "gitconfig"), []byte(gitconfig), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"init", "-q", "."}, {"add", "-A"}, {"commit", "-qm", "initial"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = gitEnv(filepath.Join(root, "gitconfig"))
		if b, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", args[0], err, b)
		}
	}
	return nil
}

// agentEnv is the agent's whole environment apart from its tool variables:
// a run-local HOME, so no dotfile, global git ignore or herma credential of
// the user's applies; the user's PATH, locale and Go caches; and the eval's
// git identity.
func agentEnv(root string) []string {
	home := filepath.Join(root, "userhome")
	_ = os.MkdirAll(home, 0o700)
	env := []string{"HOME=" + home}
	for _, key := range []string{"PATH", "TERM", "LANG", "LC_ALL", "LC_CTYPE", "USER", "LOGNAME", "SHELL", "TMPDIR"} {
		if v, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+v)
		}
	}
	env = append(env, goCaches()...)
	return append(env, gitVars(filepath.Join(root, "gitconfig"))...)
}

// goCaches keeps the user's Go build and module caches, which a fresh HOME
// would otherwise move, so sandboxed runs without network can still build.
var goCaches = sync.OnceValue(func() []string {
	out, err := exec.Command("go", "env", "GOCACHE", "GOMODCACHE", "GOPATH").Output()
	if err != nil {
		return nil
	}
	v := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(v) != 3 {
		return nil
	}
	return []string{"GOCACHE=" + v[0], "GOMODCACHE=" + v[1], "GOPATH=" + v[2]}
})

// scrub replaces every secret in the run's files, so transcripts and agent
// output can be kept.
func scrub(root string, secrets []string) error {
	if len(secrets) == 0 {
		return nil
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		clean := b
		for _, s := range secrets {
			if s != "" {
				clean = bytes.ReplaceAll(clean, []byte(s), []byte("[REDACTED]"))
			}
		}
		if bytes.Equal(clean, b) {
			return nil
		}
		return os.WriteFile(path, clean, 0o600)
	})
}
