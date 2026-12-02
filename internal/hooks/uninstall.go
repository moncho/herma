package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// UninstallUser undoes InstallUser and InstallUserPlugin: it removes herma's
// SessionStart hook from ~/.claude/settings.json and from hooks.json in
// codexHome, and the herma plugin's folder, options and tool permissions
// from the Claude settings. Everything else in those files is kept, and keys
// herma emptied are dropped. Missing files are left missing.
func UninstallUser(home, codexHome string) ([]Installation, error) {
	if !filepath.IsAbs(codexHome) {
		return nil, errors.New("the Codex home must be an absolute path")
	}
	claude, err := uninstallIn(home, plan{client: "claude", path: filepath.Join(".claude", "settings.json")}, func(data []byte) ([]byte, error) {
		out, _, err := unmerge(data)
		if err != nil {
			return nil, err
		}
		return removeUserPlugin(out, isHermaPlugin)
	})
	if err != nil {
		return nil, err
	}
	codexHome = filepath.Clean(codexHome)
	codex, err := uninstallIn(filepath.Dir(codexHome), plan{client: "codex", path: filepath.Join(filepath.Base(codexHome), "hooks.json")}, func(data []byte) ([]byte, error) {
		out, _, err := unmerge(data)
		return out, err
	})
	return append(claude, codex...), err
}

func uninstallIn(dir string, p plan, change func([]byte) ([]byte, error)) ([]Installation, error) {
	root, abs, err := openDirectory(dir, "home directory")
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	p.before, p.info, err = readConfig(root, p.path)
	if err != nil {
		return nil, fmt.Errorf("inspect %s: %w", filepath.Join(abs, p.path), err)
	}
	if p.before == nil {
		return []Installation{{Client: p.client, Path: filepath.Join(abs, p.path), ID: "herma-session-start-v2"}}, nil
	}
	if p.after, err = change(p.before); err != nil {
		return nil, fmt.Errorf("invalid settings %s: %w", filepath.Join(abs, p.path), err)
	}
	return commit(root, abs, []plan{p})
}

// removeUserPlugin drops what mergeUserPlugin added: plugin folders for
// which isPlugin reports true, the herma plugin options and its two tool
// permissions.
func removeUserPlugin(data []byte, isPlugin func(dir string) bool) ([]byte, error) {
	if data == nil {
		return nil, nil
	}
	settings, err := parseSettings(data)
	if err != nil {
		return nil, err
	}
	changed := false
	if env, ok := settings.get("env"); ok {
		envObject, valid := env.(*object)
		if !valid {
			return nil, errors.New("env must be a JSON object")
		}
		if raw, ok := envObject.get(pluginDirsKey); ok {
			value, valid := raw.(string)
			if !valid {
				return nil, fmt.Errorf("env.%s must be a string", pluginDirsKey)
			}
			var kept []string
			for _, d := range filepath.SplitList(value) {
				if d != "" && !isPlugin(d) {
					kept = append(kept, d)
				}
			}
			if joined := strings.Join(kept, string(os.PathListSeparator)); joined != value {
				changed = true
				if joined == "" {
					envObject.remove(pluginDirsKey)
				} else {
					envObject.set(pluginDirsKey, joined)
				}
			}
		}
		dropIfEmpty(settings, "env", envObject)
	}
	if raw, ok := settings.get("pluginConfigs"); ok {
		configs, valid := raw.(*object)
		if !valid {
			return nil, errors.New("pluginConfigs must be a JSON object")
		}
		if _, ok := configs.get(pluginName); ok {
			configs.remove(pluginName)
			changed = true
		}
		dropIfEmpty(settings, "pluginConfigs", configs)
	}
	if raw, ok := settings.get("permissions"); ok {
		permissions, valid := raw.(*object)
		if !valid {
			return nil, errors.New("permissions must be a JSON object")
		}
		if rawAllow, ok := permissions.get("allow"); ok {
			allow, valid := rawAllow.([]any)
			if !valid {
				return nil, errors.New("permissions.allow must be an array")
			}
			kept := slices.DeleteFunc(slices.Clone(allow), func(v any) bool {
				s, ok := v.(string)
				return ok && slices.Contains(pluginTools, s)
			})
			if len(kept) != len(allow) {
				changed = true
				if len(kept) == 0 {
					permissions.remove("allow")
				} else {
					permissions.set("allow", kept)
				}
			}
		}
		dropIfEmpty(settings, "permissions", permissions)
	}
	if !changed {
		return data, nil
	}
	return encodeSettings(settings)
}

func dropIfEmpty(parent *object, key string, child *object) {
	if len(child.keys) == 0 {
		parent.remove(key)
	}
}

// RemovePlugin deletes the herma plugin folder that WritePlugin made in
// dataDir, and nothing that is not a herma plugin.
func RemovePlugin(dataDir string) (string, bool, error) {
	dir := filepath.Join(dataDir, pluginDir)
	if !isHermaPlugin(dir) {
		return dir, false, nil
	}
	return dir, true, os.RemoveAll(dir)
}
