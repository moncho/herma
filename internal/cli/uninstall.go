package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/moncho/herma/internal/hooks"
	"github.com/moncho/herma/internal/rules"
)

// uninstallService stops the background service; tests replace it.
var uninstallService = func(stdout io.Writer) error {
	if runtime.GOOS != "darwin" {
		_, err := stdout.Write([]byte(`{"status":"not supported here"}`))
		return err
	}
	l, err := systemLaunchd()
	if err != nil {
		return err
	}
	return serviceStop(l, stdout)
}

// uninstallCommand undoes what setup and hook install wrote: the launch
// agent, the session hooks, the Claude Code plugin and its settings, and the
// generated principle files. The credentials and the database stay.
func uninstallCommand(cfg config, args []string, stdout, stderr io.Writer) error {
	if err := noOptions("uninstall", args, stderr); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	codexHome, err := rules.CodexHome()
	if err != nil {
		return err
	}
	if codexHome, err = filepath.Abs(codexHome); err != nil {
		return err
	}
	result := map[string]any{}

	var service bytes.Buffer
	if err := uninstallService(&service); err != nil {
		return err
	}
	result["service"] = json.RawMessage(service.Bytes())

	settings, err := hooks.UninstallUser(home, codexHome)
	if err != nil {
		return err
	}
	result["settings"] = settings

	global, err := rules.SyncGlobal(home, nil)
	if err != nil {
		return err
	}
	codexBlock, err := rules.SyncCodexBlock(codexHome, nil)
	if err != nil {
		return err
	}
	result["principles_removed"] = map[string]bool{"claude": global, "codex": codexBlock}

	plugin, removed, err := hooks.RemovePlugin(cfg.dir)
	if err != nil {
		return err
	}
	result["plugin"] = map[string]any{"path": plugin, "removed": removed}

	result["kept"] = cfg.dir
	result["next"] = "Bound repositories keep .herma-project.json and .claude/rules/herma/; delete them where you no longer want herma. Delete " + cfg.dir + " to remove your identities and records too."
	return output(stdout, result)
}
