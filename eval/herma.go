package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/moncho/herma/internal/hooks"
)

// agentIdentity is the identity sessions under test use on the batch's server.
const agentIdentity = "eval-agent"

// Herma is a throwaway herma server for one batch, holding the accepted
// knowledge of the cases that have some. A session reaches it the way a real
// one does: the session hook lists the titles and the herma command reads a
// record. Nothing of the user's own herma is read or written.
type Herma struct {
	hookURL                        string
	bin, url, clientFile, identity string
	projects                       map[string]string // case name to project ID
	secrets                        []string
	server                         *exec.Cmd
}

// StartHerma builds herma from module (the repository root), starts it on a
// free loopback port with fresh credentials under dir, and stores each
// case's knowledge as accepted records of a project named after the case.
// dir must be short enough for a Unix socket path.
func StartHerma(ctx context.Context, module, dir string, cases []Case) (h *Herma, err error) {
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
		return nil, err
	}
	h = &Herma{identity: agentIdentity, bin: filepath.Join(dir, "bin", "herma"), clientFile: filepath.Join(dir, "agent.json"), projects: map[string]string{}}
	build := exec.CommandContext(ctx, "go", "build", "-o", h.bin, "./cmd/herma")
	build.Dir = module
	if out, err := build.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("build herma: %v: %s", err, firstLine(string(out)))
	}
	credentials := filepath.Join(dir, "credentials.json")
	owner := []string{"--credentials", credentials}
	if _, err := h.run(ctx, append(owner, "init")...); err != nil {
		return nil, err
	}
	if _, err := h.run(ctx, append(owner, "identity", "add", agentIdentity, "--client-file", h.clientFile)...); err != nil {
		return nil, err
	}
	client, err := os.ReadFile(h.clientFile)
	if err != nil {
		return nil, err
	}
	h.secrets = jsonSecrets(client)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	address := listener.Addr().String()
	listener.Close()
	h.url = "http://" + address
	h.server = exec.Command(h.bin, append(owner, "serve", "--db", filepath.Join(dir, "herma.sqlite3"), "--listen", address)...)
	var serverLog bytes.Buffer
	h.server.Stderr = &serverLog
	if err := h.server.Start(); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			h.Stop()
		}
	}()
	if err := waitHealthy(ctx, h.url); err != nil {
		return nil, fmt.Errorf("%w: %s", err, firstLine(serverLog.String()))
	}
	agent := []string{"--url", h.url, "--credentials", h.clientFile, "--identity", agentIdentity}
	for _, c := range cases {
		if len(c.Knowledge) == 0 {
			continue
		}
		id, err := h.create(ctx, append(agent, "create", "--kind", "project", "--title", c.Name, "--status", "active")...)
		if err != nil {
			return nil, err
		}
		h.projects[c.Name] = id
		for _, k := range c.Knowledge {
			// The reviewer writes over the socket next to the credentials file.
			if _, err := h.create(ctx, append(owner, "--url", h.url, "--identity", "owner", "create", "--kind", "knowledge",
				"--project", id, "--title", k.Title, "--body", k.Body, "--status", "accepted", "--sources", "eval case "+c.Name)...); err != nil {
				return nil, err
			}
		}
	}
	return h, nil
}

// Stop ends the server.
func (h *Herma) Stop() {
	if h == nil || h.server == nil || h.server.Process == nil {
		return
	}
	_ = h.server.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() { _ = h.server.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = h.server.Process.Kill()
		<-done
	}
}

// Bind binds the checkout in dir to the case's project, so the session hook
// lists its knowledge there.
func (h *Herma) Bind(ctx context.Context, dir, caseName string) error {
	id, ok := h.projects[caseName]
	if !ok {
		return fmt.Errorf("case %s has no project on the eval server", caseName)
	}
	_, err := h.run(ctx, "--url", h.url, "--credentials", h.clientFile, "--identity", h.identity, "project", "bind", "--project", id, "--dir", dir)
	return err
}

// Env is what a session needs to reach the server with the herma command:
// where it is, who to be, and this build of herma first on the PATH.
func (h *Herma) Env() []string {
	return []string{"HERMA_URL=" + h.url, "HERMA_CREDENTIALS=" + h.clientFile, "HERMA_IDENTITY=" + h.identity,
		"PATH=" + filepath.Dir(h.bin) + string(os.PathListSeparator) + os.Getenv("PATH")}
}

// InstallClaudeHook writes the session hook into home/.claude/settings.json,
// as herma hook install does.
func (h *Herma) InstallClaudeHook(home string) error {
	command := func(client string) (string, error) {
		url := h.hookURL
		if url == "" {
			url = h.url
		}
		return hooks.QuoteCommand([]string{h.bin, "--url", url, "--credentials", h.clientFile, "--identity", h.identity, "hook", "session-start", "--client", client})
	}
	_, err := hooks.InstallUser(home, filepath.Join(home, ".codex"), "claude", command, true)
	return err
}

func (h *Herma) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, h.bin, args...)
	// Only the flags select the server and identity, never the user's own setup.
	cmd.Env = []string{"HOME=" + filepath.Dir(filepath.Dir(h.bin)), "PATH=" + os.Getenv("PATH")}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("herma %s: %v: %s", commandName(args), err, firstLine(stderr.String()))
	}
	return out, nil
}

// create runs a create command and returns the new record's ID.
func (h *Herma) create(ctx context.Context, args ...string) (string, error) {
	out, err := h.run(ctx, args...)
	if err != nil {
		return "", err
	}
	var r struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &r); err != nil || r.ID == "" {
		return "", fmt.Errorf("herma %s: no record ID in %q", commandName(args), firstLine(string(out)))
	}
	return r.ID, nil
}

// commandName is the first argument that is not a global flag or its value.
func commandName(args []string) string {
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "--") {
			i++
			continue
		}
		return args[i]
	}
	return ""
}

func waitHealthy(ctx context.Context, url string) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/health", nil)
		if err != nil {
			return err
		}
		response, err := http.DefaultClient.Do(request)
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return errors.New("the eval's herma server did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
