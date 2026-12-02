// Package hooks installs user-level session hooks and removes old project-level
// ones without changing unrelated settings. Every destination is validated
// before any configuration is replaced.
package hooks

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	HookID         = "herma-session-start-v2"
	marker         = " # herma-managed:session-start:v2"
	legacyMarker   = " # herma-managed:session-start:v1"
	maxConfigBytes = 2 << 20
)

// ErrDiffers reports an existing herma setup that the install would change
// without having been asked to.
var ErrDiffers = errors.New("herma is already set up with a different command or options")

type Installation struct {
	Client  string `json:"client"`
	Path    string `json:"path"`
	ID      string `json:"id"`
	Changed bool   `json:"changed"`
}

// QuoteCommand quotes an absolute executable and its arguments for a POSIX
// shell. No shell expansion occurs, including for dollars, backticks or quotes.
// Callers supply credential paths, never tokens, in this persisted command.
func QuoteCommand(args []string) (string, error) {
	if len(args) == 0 || !filepath.IsAbs(args[0]) {
		return "", errors.New("hook executable must be an absolute path")
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		if strings.ContainsAny(arg, "\x00\r\n") || !utf8.ValidString(arg) {
			return "", errors.New("hook arguments must be valid UTF-8 without NUL or line breaks")
		}
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	return strings.Join(quoted, " "), nil
}

type plan struct {
	client string
	path   string
	before []byte
	info   os.FileInfo
	after  []byte
	staged string
}

// InstallUser is herma's hook installer: it creates or updates the managed
// SessionStart hook at user level, so it runs in every folder:
// ~/.claude/settings.json for Claude and hooks.json in codexHome (Codex's
// $CODEX_HOME, normally ~/.codex) for Codex. When codexHome is not directly
// in home, the Codex file is committed after the Claude one, not with it.
// command returns the safely quoted command (normally from QuoteCommand) for
// each client. The stable shell-comment marker identifies only this
// installer's own entry. Existing malformed JSON, duplicate keys, and symlink
// destinations are errors. An existing managed hook with a different command
// is replaced only when replace is set; otherwise InstallUser returns
// ErrDiffers. File replacements are individually atomic; a rare commit
// failure may return already-completed installations alongside its error.
func InstallUser(home, codexHome, client string, command func(client string) (string, error), replace bool) ([]Installation, error) {
	if !filepath.IsAbs(codexHome) {
		return nil, errors.New("the Codex home must be an absolute path")
	}
	codexHome = filepath.Clean(codexHome)
	claude := plan{client: "claude", path: filepath.Join(".claude", "settings.json")}
	codexRoot := filepath.Dir(codexHome)
	codex := plan{client: "codex", path: filepath.Join(filepath.Base(codexHome), "hooks.json")}
	switch client {
	case "claude":
		return install(home, []plan{claude}, command, replace)
	case "codex":
		return install(codexRoot, []plan{codex}, command, replace)
	case "both":
		if codexRoot == filepath.Clean(home) {
			return install(home, []plan{claude, codex}, command, replace)
		}
		installed, err := install(home, []plan{claude}, command, replace)
		if err != nil {
			return nil, err
		}
		more, err := install(codexRoot, []plan{codex}, command, replace)
		return append(installed, more...), err
	}
	return nil, errors.New("hook client must be claude, codex, or both")
}

// RemoveProject deletes herma's managed SessionStart entry from a checkout's
// project-level hook files, leaving every other setting. Absent files stay
// absent.
func RemoveProject(dir, client string) ([]Installation, error) {
	claude := plan{client: "claude", path: filepath.Join(".claude", "settings.local.json")}
	codex := plan{client: "codex", path: filepath.Join(".codex", "hooks.json")}
	var plans []plan
	switch client {
	case "claude":
		plans = []plan{claude}
	case "codex":
		plans = []plan{codex}
	case "both":
		plans = []plan{claude, codex}
	default:
		return nil, errors.New("hook client must be claude, codex, or both")
	}
	root, abs, err := openDirectory(dir, "checkout")
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	for i := range plans {
		p := &plans[i]
		p.before, p.info, err = readConfig(root, p.path)
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", filepath.Join(abs, p.path), err)
		}
		p.after, _, err = unmerge(p.before)
		if err != nil {
			return nil, fmt.Errorf("invalid hook configuration %s: %w", filepath.Join(abs, p.path), err)
		}
		if p.after == nil {
			p.after = p.before
		}
	}
	return commit(root, abs, plans)
}

// install merges the managed hook into each plan's file under dir.
func install(dir string, plans []plan, command func(client string) (string, error), replace bool) ([]Installation, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("project directory is required")
	}
	root, abs, err := openDirectory(dir, "project directory")
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	for i := range plans {
		p := &plans[i]
		cmd, err := command(p.client)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(cmd) == "" || strings.ContainsAny(cmd, "\x00\r\n") || !utf8.ValidString(cmd) || strings.Contains(cmd, "herma-managed:session-start:") {
			return nil, errors.New("hook command must be nonempty, single-line, and contain no managed hook marker")
		}
		p.before, p.info, err = readConfig(root, p.path)
		if err != nil {
			return nil, fmt.Errorf("inspect %s: %w", filepath.Join(abs, p.path), err)
		}
		p.after, err = merge(p.before, p.client, cmd+marker, replace)
		if errors.Is(err, ErrDiffers) {
			return nil, fmt.Errorf("%s: %w", filepath.Join(abs, p.path), err)
		}
		if err != nil {
			return nil, fmt.Errorf("invalid hook configuration %s: %w", filepath.Join(abs, p.path), err)
		}
	}
	return commit(root, abs, plans)
}

// commit stages every changed plan, rechecks that no destination changed in
// the meantime, then renames the staged files into place.
func commit(root *os.Root, abs string, plans []plan) ([]Installation, error) {
	// Stage all files first, so malformed or unwritable second destinations do
	// not cause an otherwise valid first destination to be overwritten.
	defer func() {
		for _, p := range plans {
			if p.staged != "" {
				_ = root.Remove(p.staged)
			}
		}
	}()
	for i := range plans {
		p := &plans[i]
		if bytes.Equal(p.before, p.after) {
			continue
		}
		parent := filepath.Dir(p.path)
		if err := root.Mkdir(parent, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create hook directory %s: %w", filepath.Join(abs, parent), err)
		}
		if err := checkDirectory(root, parent); err != nil {
			return nil, err
		}
		staged, err := stage(root, parent, p.after)
		if err != nil {
			return nil, fmt.Errorf("prepare %s: %w", filepath.Join(abs, p.path), err)
		}
		p.staged = staged
	}
	// Refuse a changed destination instead of overwriting another editor's work.
	for _, p := range plans {
		current, info, err := readConfig(root, p.path)
		if err != nil {
			return nil, fmt.Errorf("recheck %s: %w", filepath.Join(abs, p.path), err)
		}
		if !bytes.Equal(current, p.before) || (info == nil) != (p.info == nil) || (info != nil && !os.SameFile(info, p.info)) {
			return nil, fmt.Errorf("hook configuration %s changed during installation; retry", filepath.Join(abs, p.path))
		}
	}
	installed := make([]Installation, 0, len(plans))
	for i := range plans {
		p := &plans[i]
		changed := p.staged != ""
		if changed {
			if err := root.Rename(p.staged, p.path); err != nil {
				return installed, fmt.Errorf("replace %s (%d earlier configurations completed): %w", filepath.Join(abs, p.path), len(installed), err)
			}
			p.staged = ""
		}
		installed = append(installed, Installation{Client: p.client, Path: filepath.Join(abs, p.path), ID: HookID, Changed: changed})
	}
	return installed, nil
}

// parseSettings decodes a settings file as an ordered object; nil data is an
// empty object.
func parseSettings(data []byte) (*object, error) {
	if data == nil {
		return newObject(), nil
	}
	if !utf8.Valid(data) {
		return nil, errors.New("configuration must be valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := parseJSON(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("configuration must contain exactly one JSON object")
	}
	settings, ok := value.(*object)
	if !ok {
		return nil, errors.New("configuration must be a JSON object")
	}
	return settings, nil
}

// encodeSettings writes settings back with two-space indentation and no HTML
// escaping, refusing results above the size limit.
func encodeSettings(settings *object) ([]byte, error) {
	var result bytes.Buffer
	encoder := json.NewEncoder(&result)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(settings); err != nil {
		return nil, err
	}
	if result.Len() > maxConfigBytes {
		return nil, errors.New("updated configuration would exceed 2 MiB")
	}
	return result.Bytes(), nil
}

// openDirectory opens an existing, non-symlink directory as a root, checking
// it did not change between inspection and opening.
func openDirectory(dir, what string) (*os.Root, string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", fmt.Errorf("resolve %s: %w", what, err)
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, "", fmt.Errorf("inspect %s: %w", what, err)
	}
	if !info.IsDir() {
		return nil, "", fmt.Errorf("%s must be an existing directory, not a symlink", what)
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, "", fmt.Errorf("open %s: %w", what, err)
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = root.Close()
		return nil, "", fmt.Errorf("%s changed while opening; retry installation", what)
	}
	return root, abs, nil
}

func checkDirectory(root *os.Root, path string) error {
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("hook directory %s must be a directory, not a symlink", path)
	}
	return nil
}

func readConfig(root *os.Root, path string) ([]byte, os.FileInfo, error) {
	if err := checkDirectory(root, filepath.Dir(path)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errors.New("hook configuration must be a regular file, not a symlink")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, nil, errors.New("hook configuration changed while opening; retry")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxConfigBytes {
		return nil, nil, errors.New("hook configuration exceeds 2 MiB")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil, errors.New("existing hook configuration is empty")
	}
	return data, info, nil
}

func stage(root *os.Root, parent string, data []byte) (string, error) {
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", err
	}
	name := filepath.Join(parent, ".herma-hooks-"+hex.EncodeToString(entropy[:])+".tmp")
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	keep := false
	defer func() {
		_ = f.Close()
		if !keep {
			_ = root.Remove(name)
		}
	}()
	if err := f.Chmod(0600); err != nil {
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		return "", err
	}
	if err := f.Sync(); err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	keep = true
	return name, nil
}

func merge(data []byte, client, command string, replace bool) ([]byte, error) {
	settings, err := parseSettings(data)
	if err != nil {
		return nil, err
	}
	hookSettings := newObject()
	if raw, ok := settings.get("hooks"); ok {
		var valid bool
		hookSettings, valid = raw.(*object)
		if !valid {
			return nil, errors.New("hooks must be a JSON object")
		}
	}
	groups := []any{}
	if raw, ok := hookSettings.get("SessionStart"); ok {
		var valid bool
		groups, valid = raw.([]any)
		if !valid {
			return nil, errors.New("SessionStart hooks must be an array")
		}
	}
	handler := map[string]any{"type": "command", "command": command, "timeout": 6, "async": false}
	if client == "codex" {
		handler["additionalContextLimit"] = 70000
		// Codex's /hooks list names each hook by its status message.
		handler["statusMessage"] = "Loading herma principles"
	}
	// An omitted matcher covers every SessionStart source, including Claude's
	// fork events and future lifecycle sources, without client-specific filters.
	desired := map[string]any{"hooks": []any{handler}}
	managed := -1
	for index, raw := range groups {
		group, ok := raw.(*object)
		if !ok {
			return nil, errors.New("each SessionStart matcher group must be an object")
		}
		if m, ok := group.get("matcher"); ok {
			if _, valid := m.(string); !valid {
				return nil, errors.New("SessionStart matcher must be a string")
			}
		}
		rawHandlers, _ := group.get("hooks")
		handlers, ok := rawHandlers.([]any)
		if !ok {
			return nil, errors.New("each SessionStart matcher group must contain a hooks array")
		}
		for _, raw := range handlers {
			h, ok := raw.(*object)
			if !ok {
				return nil, errors.New("each SessionStart handler must be an object")
			}
			rawKind, _ := h.get("type")
			kind, ok := rawKind.(string)
			if !ok || kind == "" {
				return nil, errors.New("each SessionStart handler must have a string type")
			}
			rawCommand, _ := h.get("command")
			cmd, _ := rawCommand.(string)
			if kind == "command" && strings.TrimSpace(cmd) == "" {
				return nil, errors.New("each command handler must have a nonempty command")
			}
			if !strings.Contains(cmd, "herma-managed:session-start:") {
				continue
			}
			if !(strings.HasSuffix(cmd, marker) || strings.HasSuffix(cmd, legacyMarker)) || kind != "command" || len(handlers) != 1 || managed >= 0 {
				return nil, errors.New("managed herma hook has a conflicting marker or shares a group; separate or remove that entry before reinstalling")
			}
			for _, key := range group.keys {
				if key != "matcher" && key != "hooks" {
					return nil, errors.New("managed herma matcher group has custom fields; remove its managed marker to preserve it separately")
				}
			}
			for _, key := range h.keys {
				if key != "type" && key != "command" && key != "timeout" && key != "async" && key != "additionalContextLimit" && key != "statusMessage" {
					return nil, errors.New("managed herma hook has custom fields; remove its managed marker to preserve it separately")
				}
			}
			if !replace && strings.TrimSuffix(strings.TrimSuffix(cmd, marker), legacyMarker) != strings.TrimSuffix(command, marker) {
				return nil, fmt.Errorf("%w, running %s", ErrDiffers, cmd)
			}
			managed = index
		}
	}
	if managed >= 0 {
		groups[managed] = desired
	} else {
		groups = append(groups, desired)
	}
	hookSettings.set("SessionStart", groups)
	settings.set("hooks", hookSettings)
	return encodeSettings(settings)
}

// unmerge removes herma's managed SessionStart groups and drops SessionStart
// and hooks when they end up empty. It reports whether anything was removed.
func unmerge(data []byte) ([]byte, bool, error) {
	if data == nil {
		return nil, false, nil
	}
	settings, err := parseSettings(data)
	if err != nil {
		return nil, false, err
	}
	raw, ok := settings.get("hooks")
	if !ok {
		return data, false, nil
	}
	hookSettings, valid := raw.(*object)
	if !valid {
		return nil, false, errors.New("hooks must be a JSON object")
	}
	rawGroups, ok := hookSettings.get("SessionStart")
	if !ok {
		return data, false, nil
	}
	groups, valid := rawGroups.([]any)
	if !valid {
		return nil, false, errors.New("SessionStart hooks must be an array")
	}
	kept := []any{}
	for _, raw := range groups {
		if managedGroup(raw) {
			continue
		}
		kept = append(kept, raw)
	}
	if len(kept) == len(groups) {
		return data, false, nil
	}
	if len(kept) == 0 {
		hookSettings.remove("SessionStart")
	} else {
		hookSettings.set("SessionStart", kept)
	}
	if len(hookSettings.keys) == 0 {
		settings.remove("hooks")
	}
	out, err := encodeSettings(settings)
	return out, true, err
}

// managedGroup reports whether a SessionStart group is herma's own entry.
func managedGroup(raw any) bool {
	group, ok := raw.(*object)
	if !ok {
		return false
	}
	rawHandlers, _ := group.get("hooks")
	handlers, ok := rawHandlers.([]any)
	if !ok || len(handlers) != 1 {
		return false
	}
	h, ok := handlers[0].(*object)
	if !ok {
		return false
	}
	rawCommand, _ := h.get("command")
	cmd, _ := rawCommand.(string)
	return strings.HasSuffix(cmd, marker) || strings.HasSuffix(cmd, legacyMarker)
}

// object is a parsed JSON object that keeps its key order, so rewriting a
// settings file changes only the entries this installer manages.
type object struct {
	keys   []string
	values map[string]any
}

func newObject() *object { return &object{values: map[string]any{}} }

func (o *object) get(key string) (any, bool) {
	value, ok := o.values[key]
	return value, ok
}

func (o *object) set(key string, value any) {
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *object) remove(key string) {
	if _, ok := o.values[key]; !ok {
		return
	}
	delete(o.values, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			break
		}
	}
}

func (o *object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		for j, value := range []any{key, o.values[key]} {
			if j > 0 {
				buf.WriteByte(':')
			}
			data, err := marshalLiteral(value)
			if err != nil {
				return nil, err
			}
			buf.Write(data)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// marshalLiteral keeps <, > and & as written. The top-level encoder cannot
// undo HTML escaping that a nested MarshalJSON has already applied.
func marshalLiteral(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Decode without losing large numeric settings or silently dropping duplicate
// keys. Both would otherwise corrupt unrelated settings during a merge.
func parseJSON(dec *json.Decoder, depth int) (any, error) {
	if depth > 100 {
		return nil, errors.New("hook configuration JSON is nested too deeply")
	}
	token, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("parse hook JSON: %w", err)
	}
	switch token {
	case json.Delim('{'):
		value := newObject()
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, errors.New("JSON object key must be a string")
			}
			if _, exists := value.get(name); exists {
				return nil, errors.New("hook configuration contains a duplicate JSON object key")
			}
			item, err := parseJSON(dec, depth+1)
			if err != nil {
				return nil, err
			}
			value.set(name, item)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return value, nil
	case json.Delim('['):
		value := []any{}
		for dec.More() {
			item, err := parseJSON(dec, depth+1)
			if err != nil {
				return nil, err
			}
			value = append(value, item)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return value, nil
	default:
		return token, nil
	}
}
