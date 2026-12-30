package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/moncho/herma/internal/rules"
)

// Agent is one tool under test.
type Agent interface {
	Name() string
	// Prepare builds the tool's home under root, with or without herma's
	// principle file, and returns the environment entries that select it
	// and the secret values to scrub from the run's files afterwards.
	Prepare(root string, principles []byte, with bool) (env, secrets []string, err error)
	// Command runs the prompt headless in dir, writing its files to out.
	Command(ctx context.Context, dir, prompt, out string) *exec.Cmd
	// Final is the agent's last message.
	Final(out string) string
	// Outside lists paths outside dir the agent named; nil when sandboxed.
	Outside(out, dir string) []string
}

// Claude runs claude -p with a fresh config folder and a subscription token.
type Claude struct{ Model, TokenFile string }

func (Claude) Name() string { return "claude" }

func (c Claude) Prepare(root string, principles []byte, with bool) ([]string, []string, error) {
	home := filepath.Join(root, "home")
	cfg := filepath.Join(home, ".claude")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		return nil, nil, err
	}
	if with {
		if _, err := rules.SyncGlobal(home, principles); err != nil {
			return nil, nil, err
		}
	}
	b, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return nil, nil, fmt.Errorf("claude token: %w", err)
	}
	token := strings.TrimSpace(string(b))
	return []string{"CLAUDE_CONFIG_DIR=" + cfg, "CLAUDE_CODE_OAUTH_TOKEN=" + token}, []string{token}, nil
}

// UseHerma installs herma's session hook in the config folder Prepare made.
func (c Claude) UseHerma(root string, h *Herma) ([]string, error) {
	return h.Env(), h.InstallClaudeHook(filepath.Join(root, "home"))
}

func (c Claude) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	args := []string{"-p", prompt, "--output-format", "stream-json", "--verbose",
		"--max-turns", "40", "--permission-mode", "bypassPermissions"}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	return exec.CommandContext(ctx, "claude", args...)
}

func (Claude) Final(out string) string {
	b, _ := os.ReadFile(filepath.Join(out, "transcript.jsonl"))
	return ClaudeFinal(b)
}

func (c Claude) Outside(out, dir string) []string {
	b, _ := os.ReadFile(filepath.Join(out, "transcript.jsonl"))
	session := filepath.Dir(out)
	return outsidePaths(ClaudeToolInputs(b), filepath.Dir(dir), dir, filepath.Join(session, "userhome"), session)
}

// Codex runs codex exec in its workspace-write sandbox with a fresh home.
type Codex struct{ Model, AuthFile string }

func (Codex) Name() string { return "codex" }

func (c Codex) Prepare(root string, principles []byte, with bool) ([]string, []string, error) {
	home := filepath.Join(root, "codex")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, nil, err
	}
	auth, err := os.ReadFile(c.AuthFile)
	if err != nil {
		return nil, nil, fmt.Errorf("codex auth: %w", err)
	}
	if err := os.WriteFile(filepath.Join(home, "auth.json"), auth, 0o600); err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(fmt.Sprintf("model = %q\n", c.Model)), 0o600); err != nil {
		return nil, nil, err
	}
	if with {
		if _, err := rules.SyncCodexBlock(home, principles); err != nil {
			return nil, nil, err
		}
	}
	return []string{"CODEX_HOME=" + home}, jsonSecrets(auth), nil
}

// jsonSecrets lists the long string values in a JSON document, such as the
// tokens in Codex's auth.json.
func jsonSecrets(doc []byte) []string {
	var v any
	if json.Unmarshal(doc, &v) != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if len(x) >= 16 {
				out = append(out, x)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

func (c Codex) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	// workspace-write keeps .git read-only unless it is a writable root.
	roots := fmt.Sprintf("sandbox_workspace_write.writable_roots=[%q]", filepath.Join(dir, ".git"))
	return exec.CommandContext(ctx, "codex", "exec", "--json", "--skip-git-repo-check",
		"--sandbox", "workspace-write", "-c", roots, "-m", c.Model, "-C", dir,
		"-o", filepath.Join(out, "last.txt"), prompt)
}

func (Codex) Final(out string) string {
	b, _ := os.ReadFile(filepath.Join(out, "last.txt"))
	return string(b)
}

func (Codex) Outside(string, string) []string { return nil }

// Stub runs a shell script instead of a model, for testing the runner. The
// script sees OUT (the output folder) and ROOT (the run folder); Secrets
// stand in for credentials the runner must scrub.
type Stub struct {
	Script  string
	Secrets []string
}

func (Stub) Name() string { return "stub" }

func (s Stub) Prepare(string, []byte, bool) ([]string, []string, error) {
	return nil, s.Secrets, nil
}

// UseHerma gives the script the herma command; a script has no session hook.
func (Stub) UseHerma(_ string, h *Herma) ([]string, error) { return h.Env(), nil }

func (s Stub) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "sh", "-c", s.Script)
	cmd.Env = []string{"OUT=" + out, "ROOT=" + filepath.Dir(dir)}
	return cmd
}

func (Stub) Final(out string) string {
	b, _ := os.ReadFile(filepath.Join(out, "last.txt"))
	return string(b)
}

func (Stub) Outside(string, string) []string { return nil }
