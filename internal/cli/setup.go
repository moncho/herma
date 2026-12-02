package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/moncho/herma/internal/rules"
)

// setupService, setupServiceInstalled and setupWait are the steps tests
// replace: starting the background service, finding one already installed,
// and how long to wait for it to answer.
var (
	setupService = func(cfg config, args []string, stdout, stderr io.Writer) error {
		if runtime.GOOS != "darwin" {
			return errServiceUnsupported
		}
		return serviceCommand(cfg, args, stdout, stderr)
	}
	setupServiceInstalled = func() (string, bool) {
		if runtime.GOOS != "darwin" {
			return "", false
		}
		l, err := systemLaunchd()
		if err != nil {
			return "", false
		}
		_, err = os.Stat(l.plistPath())
		return l.plistPath(), err == nil
	}
	setupWait = 10 * time.Second
)

var errServiceUnsupported = errors.New("herma service works only on macOS")

// setupCommand takes a machine from nothing to a working herma: identities,
// the background service and the session hook for each client installed
// here. Every step keeps what is already there, so running it again is safe.
func setupCommand(ctx context.Context, cfg config, args []string, stdout, stderr io.Writer) error {
	fs := flags("setup", stderr)
	backupDir := fs.String("backup-dir", "", "also take snapshots into this folder")
	if err := parse(fs, args); err != nil {
		return err
	}
	result := map[string]any{}

	credentials := map[string]string{"path": cfg.credentials, "status": "kept"}
	if _, err := os.Stat(cfg.credentials); errors.Is(err, os.ErrNotExist) {
		if err := initCredentials(cfg.credentials); err != nil {
			return err
		}
		credentials["status"] = "created"
		credentials["reviewer"], credentials["agent"] = "owner", "local-agent"
	} else if err != nil {
		return err
	}
	result["credentials"] = credentials

	// A machine whose credentials could not run a server is a client of one
	// elsewhere: starting a server or a local hook here would be wrong.
	paths := []string{cfg.credentials}
	if extra := os.Getenv("HERMA_REVIEWER_CREDENTIALS"); extra != "" {
		paths = append(paths, extra)
	}
	if _, err := loadServerIdentities(paths); err != nil {
		reason := fmt.Sprintf("this machine cannot run a herma server (%v), so it looks like a client of one elsewhere", err)
		result["service"] = map[string]string{"status": "skipped", "reason": reason, "next": "on a client, use herma join with an invite from the server machine"}
		result["hook"] = map[string]string{"status": "skipped", "reason": reason}
		return output(stdout, result)
	}

	// An installed service keeps its options, such as its backup folder.
	if plist, installed := setupServiceInstalled(); installed {
		next := "herma service start rewrites it with exactly the options you give"
		if *backupDir != "" {
			next = "it keeps its options; to change them, run herma service start --backup-dir " + *backupDir
		}
		result["service"] = map[string]string{"status": "kept", "plist": plist, "next": next}
		return setupHook(ctx, cfg, result, stdout, stderr)
	}

	serviceArgs := []string{"start"}
	if *backupDir != "" {
		serviceArgs = append(serviceArgs, "--backup-dir", *backupDir)
	}
	var service bytes.Buffer
	switch err := setupService(cfg, serviceArgs, &service, stderr); {
	case errors.Is(err, errServiceUnsupported):
		result["service"] = map[string]string{"status": "skipped", "next": "run herma serve under your service manager"}
	case err != nil:
		return fmt.Errorf("start the service: %w", err)
	default:
		result["service"] = json.RawMessage(service.Bytes())
	}
	return setupHook(ctx, cfg, result, stdout, stderr)
}

// setupHook installs the session hook for the clients found here, waits for
// the server and prints what setup did.
func setupHook(ctx context.Context, cfg config, result map[string]any, stdout, stderr io.Writer) error {
	clients, err := installedClients()
	if err != nil {
		return err
	}
	if clients == "" {
		result["hook"] = map[string]string{"status": "skipped", "next": "install Claude Code or Codex, then run herma hook install --client claude|codex"}
	} else {
		var hook bytes.Buffer
		if err := installHook(cfg, []string{"--client", clients}, &hook, stderr); err != nil {
			return fmt.Errorf("install the session hook: %w", err)
		}
		result["hook"] = json.RawMessage(hook.Bytes())
	}

	result["server"] = waitForServer(ctx, cfg)
	return output(stdout, result)
}

// installedClients names the clients with a home folder on this machine, in
// the form hook install takes, or "" when there is neither.
func installedClients() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	codexHome, err := rules.CodexHome()
	if err != nil {
		return "", err
	}
	claude, codex := isDir(filepath.Join(home, ".claude")), isDir(codexHome)
	switch {
	case claude && codex:
		return "both", nil
	case claude:
		return "claude", nil
	case codex:
		return "codex", nil
	}
	return "", nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// waitForServer gives a freshly started service a moment to answer.
func waitForServer(ctx context.Context, cfg config) string {
	c, err := cfg.client()
	if err != nil {
		return err.Error()
	}
	deadline := time.Now().Add(setupWait)
	for {
		attempt, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err := c.Do(attempt, http.MethodGet, "/v1/whoami", nil, nil, "")
		cancel()
		if err == nil {
			return "ok"
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return "not answering yet; see server.log in " + cfg.dir
		}
		time.Sleep(200 * time.Millisecond)
	}
}
