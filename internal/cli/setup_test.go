package cli

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/moncho/herma/internal/api"
	"github.com/moncho/herma/internal/store"
)

type setupResult struct {
	Credentials map[string]string `json:"credentials"`
	Service     json.RawMessage   `json:"service"`
	Hook        json.RawMessage   `json:"hook"`
	Server      string            `json:"server"`
}

// fakeSetupService stands in for herma service start: it records the
// arguments and, given a listener, serves the API there with the
// credentials setup just wrote.
func fakeSetupService(t *testing.T, listener net.Listener, calls *[][]string) {
	t.Helper()
	previous := setupService
	t.Cleanup(func() { setupService = previous })
	setupService = func(cfg config, args []string, stdout, _ io.Writer) error {
		*calls = append(*calls, args)
		if listener != nil {
			credentials, err := loadCredentials(cfg.credentials)
			if err != nil {
				return err
			}
			db, err := store.Open(":memory:")
			if err != nil {
				return err
			}
			t.Cleanup(func() { _ = db.Close() })
			server := &http.Server{Handler: api.NewHandler(db, apiIdentities(credentials))}
			serving := listener
			go func() { _ = server.Serve(serving) }()
			t.Cleanup(func() { _ = server.Close() })
			listener = nil
		}
		_, err := stdout.Write([]byte(`{"status":"started"}`))
		return err
	}
}

func runSetup(t *testing.T, args ...string) setupResult {
	t.Helper()
	out, err := runCLI(t, append([]string{"setup"}, args...)...)
	if err != nil {
		t.Fatalf("setup: %v (%s)", err, out)
	}
	var result setupResult
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("setup output %s: %v", out, err)
	}
	return result
}

func TestSetupInitializesStartsAndHooksTheClientsFound(t *testing.T) {
	cleanEnv(t)
	home := withClaudeHome(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMA_URL", "http://"+listener.Addr().String())
	var calls [][]string
	fakeSetupService(t, listener, &calls)
	backups := t.TempDir()

	first := runSetup(t, "--backup-dir", backups)
	if first.Credentials["status"] != "created" || first.Server != "ok" {
		t.Fatalf("first setup: %+v", first)
	}
	if len(calls) != 1 || len(calls[0]) != 3 || calls[0][0] != "start" || calls[0][2] != backups {
		t.Fatalf("service calls = %v", calls)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Fatalf("claude hook: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex")); !os.IsNotExist(err) {
		t.Fatalf("codex was set up without a Codex home: %v", err)
	}
	credentials, err := os.ReadFile(filepath.Join(home, ".config", "herma", "credentials.json"))
	if err != nil {
		t.Fatal(err)
	}

	again := runSetup(t)
	if again.Credentials["status"] != "kept" || again.Server != "ok" {
		t.Fatalf("second setup: %+v", again)
	}
	if after, _ := os.ReadFile(filepath.Join(home, ".config", "herma", "credentials.json")); string(after) != string(credentials) {
		t.Fatal("second setup changed the credentials")
	}
	var hook struct {
		Installed []struct {
			Client  string `json:"client"`
			Changed bool   `json:"changed"`
		} `json:"installed"`
	}
	if err := json.Unmarshal(again.Hook, &hook); err != nil || len(hook.Installed) != 1 || hook.Installed[0].Client != "claude" || hook.Installed[0].Changed {
		t.Fatalf("second hook install: %s %v", again.Hook, err)
	}
}

func TestSetupSaysWhatItSkipped(t *testing.T) {
	cleanEnv(t)
	previousWait := setupWait
	t.Cleanup(func() { setupWait = previousWait })
	setupWait = 0
	t.Setenv("HERMA_URL", "http://127.0.0.1:1")
	previous := setupService
	t.Cleanup(func() { setupService = previous })
	setupService = func(config, []string, io.Writer, io.Writer) error { return errServiceUnsupported }

	result := runSetup(t)
	var service, hook map[string]string
	if err := json.Unmarshal(result.Service, &service); err != nil || service["status"] != "skipped" {
		t.Fatalf("service: %s %v", result.Service, err)
	}
	if err := json.Unmarshal(result.Hook, &hook); err != nil || hook["status"] != "skipped" {
		t.Fatalf("hook: %s %v", result.Hook, err)
	}
	if result.Credentials["status"] != "created" || result.Server == "ok" {
		t.Fatalf("result: %+v", result)
	}
}

func TestSetupStopsWhenTheServiceCannotStart(t *testing.T) {
	cleanEnv(t)
	previous := setupService
	t.Cleanup(func() { setupService = previous })
	setupService = func(config, []string, io.Writer, io.Writer) error { return os.ErrPermission }
	if out, err := runCLI(t, "setup"); err == nil {
		t.Fatalf("setup succeeded without a service: %s", out)
	}
}
