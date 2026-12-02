package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/moncho/herma/internal/rules"
)

func readJSONFile(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

func TestUninstallUndoesSetupAndKeepsEverythingElse(t *testing.T) {
	cleanEnv(t)
	home := withClaudeHome(t)
	codexHome := filepath.Join(home, ".codex")
	if err := os.Mkdir(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	previous := uninstallService
	t.Cleanup(func() { uninstallService = previous })
	stopped := 0
	uninstallService = func(stdout io.Writer) error {
		stopped++
		_, err := stdout.Write([]byte(`{"status":"stopped"}`))
		return err
	}

	// The user's own settings, which uninstall must leave as they were.
	settingsPath := filepath.Join(home, ".claude", "settings.json")
	mine := `{"env":{"EDITOR":"vim","CLAUDE_CODE_PLUGIN_DIRS":"/opt/other-plugin"},"permissions":{"allow":["Bash(ls:*)"]},"pluginConfigs":{"other":{"options":{"a":1}}},"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo hi"}]}]}}`
	if err := os.WriteFile(settingsPath, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(codexHome, "AGENTS.md")
	if err := os.WriteFile(agents, []byte("# My Codex notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := readJSONFile(t, settingsPath)

	if out, err := runCLI(t, "init"); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if out, err := runCLI(t, "hook", "install", "--client", "both"); err != nil {
		t.Fatalf("hook install: %v %s", err, out)
	}
	if _, err := rules.SyncGlobal(home, []byte(rules.Header+" -->\n# Global principles\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := rules.SyncCodexBlock(codexHome, []byte("# Global principles\n")); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(home, ".config", "herma")
	plugin := filepath.Join(dataDir, "plugins", "claude", ".claude-plugin")
	if err := os.MkdirAll(plugin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugin, "plugin.json"), []byte(`{"name":"herma"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(readJSONFile(t, settingsPath), want) {
		t.Fatal("hook install changed nothing; the test proves nothing")
	}

	out, err := runCLI(t, "uninstall")
	if err != nil {
		t.Fatalf("uninstall: %v %s", err, out)
	}
	if got := readJSONFile(t, settingsPath); !reflect.DeepEqual(got, want) {
		t.Fatalf("settings after uninstall:\n got %v\nwant %v", got, want)
	}
	if hooks, err := os.ReadFile(filepath.Join(codexHome, "hooks.json")); err != nil || strings.Contains(string(hooks), "herma-managed") {
		t.Fatalf("codex hooks: %s %v", hooks, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "rules", "herma", "global-principles.md")); !os.IsNotExist(err) {
		t.Fatalf("global principles left: %v", err)
	}
	if data, _ := os.ReadFile(agents); string(data) != "# My Codex notes\n" {
		t.Fatalf("AGENTS.md after uninstall: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "plugins", "claude")); !os.IsNotExist(err) {
		t.Fatalf("plugin left: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "credentials.json")); err != nil {
		t.Fatalf("credentials were removed: %v", err)
	}
	if stopped != 1 {
		t.Fatalf("service stopped %d times", stopped)
	}
	if out, err := runCLI(t, "uninstall"); err != nil {
		t.Fatalf("second uninstall: %v %s", err, out)
	}
}
