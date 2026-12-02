package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moncho/herma/internal/store"
)

func TestSetupOnAClientStartsNothingLocal(t *testing.T) {
	cleanEnv(t)
	home := withClaudeHome(t)
	var calls [][]string
	fakeSetupService(t, nil, &calls)
	path := filepath.Join(home, ".config", "herma", "credentials.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := createCredentials(path, map[string]credential{"laptop": {Token: strings.Repeat("a", 64), Role: store.RoleAgent}}); err != nil {
		t.Fatal(err)
	}
	result := runSetup(t)
	var service, hook map[string]string
	if err := json.Unmarshal(result.Service, &service); err != nil || service["status"] != "skipped" || !strings.Contains(service["reason"], "client") {
		t.Fatalf("service: %s %v", result.Service, err)
	}
	if err := json.Unmarshal(result.Hook, &hook); err != nil || hook["status"] != "skipped" {
		t.Fatalf("hook: %s %v", result.Hook, err)
	}
	if len(calls) != 0 {
		t.Fatalf("setup started a service on a client: %v", calls)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("setup installed a hook on a client: %v", err)
	}

	// A server that keeps its reviewer in a second file is still a server.
	reviewer := filepath.Join(t.TempDir(), "reviewer.json")
	if err := createCredentials(reviewer, map[string]credential{"owner": {Token: strings.Repeat("b", 64), Role: store.RoleReviewer}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMA_REVIEWER_CREDENTIALS", reviewer)
	previousWait := setupWait
	t.Cleanup(func() { setupWait = previousWait })
	setupWait = 0
	t.Setenv("HERMA_URL", "http://127.0.0.1:1")
	t.Setenv("HERMA_IDENTITY", "laptop")
	result = runSetup(t)
	var started map[string]string
	if err := json.Unmarshal(result.Service, &started); err != nil || len(calls) != 1 || started["status"] != "started" {
		t.Fatalf("server with a separate reviewer file: %s, calls %v", result.Service, calls)
	}
}

func TestSetupKeepsAnInstalledService(t *testing.T) {
	cleanEnv(t)
	withClaudeHome(t)
	var calls [][]string
	fakeSetupService(t, nil, &calls)
	previous := setupServiceInstalled
	t.Cleanup(func() { setupServiceInstalled = previous })
	setupServiceInstalled = func() (string, bool) { return "/Users/x/Library/LaunchAgents/local.herma.plist", true }
	previousWait := setupWait
	t.Cleanup(func() { setupWait = previousWait })
	setupWait = 0
	t.Setenv("HERMA_URL", "http://127.0.0.1:1")

	result := runSetup(t, "--backup-dir", t.TempDir())
	var service map[string]string
	if err := json.Unmarshal(result.Service, &service); err != nil || service["status"] != "kept" || !strings.Contains(service["next"], "--backup-dir") {
		t.Fatalf("service: %s %v", result.Service, err)
	}
	if len(calls) != 0 {
		t.Fatalf("setup rewrote an installed service: %v", calls)
	}
	if result.Credentials["status"] != "created" || len(result.Hook) == 0 {
		t.Fatalf("result: %+v", result)
	}
}
