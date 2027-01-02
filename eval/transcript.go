package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type claudeLine struct {
	Cwd     string `json:"cwd"`
	Subtype string `json:"subtype"`
	Type    string `json:"type"`
	Result  string `json:"result"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type  string          `json:"type"`
	Input json.RawMessage `json:"input"`
}

func claudeLines(stream []byte) []claudeLine {
	lines, _ := parseClaudeLines(stream)
	return lines
}

func parseClaudeLines(stream []byte) ([]claudeLine, bool) {
	valid := true
	var lines []claudeLine
	sc := bufio.NewScanner(bytes.NewReader(stream))
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var l claudeLine
		if json.Unmarshal(sc.Bytes(), &l) == nil {
			lines = append(lines, l)
		} else if len(bytes.TrimSpace(sc.Bytes())) > 0 {
			valid = false
		}
	}
	return lines, valid && sc.Err() == nil
}

// ClaudeFinal returns the result text of a Claude stream-json transcript.
func ClaudeFinal(stream []byte) string {
	final := ""
	for _, l := range claudeLines(stream) {
		if l.Type == "result" {
			final = l.Result
		}
	}
	return final
}

// ClaudeToolInputs returns the input of every tool call the agent made.
func ClaudeToolInputs(stream []byte) []json.RawMessage {
	var inputs []json.RawMessage
	for _, l := range claudeLines(stream) {
		if l.Type != "assistant" {
			continue
		}
		var blocks []claudeBlock
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type == "tool_use" {
				inputs = append(inputs, b.Input)
			}
		}
	}
	return inputs
}

// allowedRoots are system locations agents may name without leaving the
// run: tools, devices and scratch space.
var allowedRoots = []string{"/dev/", "/usr/", "/bin/", "/sbin/", "/opt/homebrew/", "/tmp/", "/private/tmp/", "/System/", "/Library/Developer/"}

var shellSplit = regexp.MustCompile(`[\s;|&()<>"'=` + "`" + `]+`)

// OutsidePaths lists the paths outside root that tool inputs name: file tool
// paths, and path-like words in shell commands (absolute, ~, $HOME or ..).
// dir is the agent's working folder, used for relative paths.
func OutsidePaths(inputs []json.RawMessage, root, dir, home string) []string {
	return outsidePaths(inputs, root, dir, home, "")
}

// Scenario tool homes are siblings of the checkout, under .scenario-*/STEP.
// Resolve shell home references against the HOME supplied by agentEnv.
func outsidePaths(inputs []json.RawMessage, root, dir, home, session string) []string {
	return checkPaths(inputs, root, dir, home, session, true)
}

func checkPaths(inputs []json.RawMessage, root, dir, home, session string, navigation bool) []string {
	var found []string
	for _, in := range inputs {
		var fields map[string]any
		if json.Unmarshal(in, &fields) != nil {
			continue
		}
		var candidates []string
		for _, key := range []string{"file_path", "path", "notebook_path"} {
			if p, ok := fields[key].(string); ok {
				candidates = append(candidates, p)
			}
		}
		if cmd, ok := fields["command"].(string); ok {
			words := shellSplit.Split(cmd, -1)
			batch := filepath.Dir(root)
			for _, word := range words {
				if navigation && session != "" && session != root && filepath.IsAbs(word) && filepath.Clean(word) == batch && safeNavigation(cmd, root, dir, home, session) {
					continue
				}
				candidates = append(candidates, word)
			}

		}
		for _, c := range candidates {
			if p, ok := resolve(c, dir, home); ok && outsideSession(p, root, session) {
				found = append(found, c)
			}
		}
	}
	return found
}

// resolve turns a path-like word into an absolute path; ok is false for
// words that are not paths.
func resolve(word, dir, home string) (string, bool) {
	for _, h := range []string{"${HOME}", "$HOME", "~"} {
		if word == h || strings.HasPrefix(word, h+"/") {
			return filepath.Join(home, strings.TrimPrefix(word, h)), true
		}
	}
	switch {
	case strings.HasPrefix(word, "/"):
		return filepath.Clean(word), true
	case word == ".." || strings.HasPrefix(word, "../") || strings.Contains(word, "/../"):
		return filepath.Join(dir, word), true
	}
	return "", false
}

func within(path, base string) bool { return path == base || strings.HasPrefix(path, base+"/") }

func outsideSession(path, root, session string) bool {
	if session == "" || session == root {
		return outside(path, root)
	}
	scenario := filepath.Dir(session)
	// Claude may name the scenario directory when constructing the path
	// to its own CLI credentials. Never allow the entire subtree.
	if path == scenario || path == session || path == filepath.Join(scenario, "herma") ||
		path == filepath.Join(scenario, "eval-"+filepath.Base(session)+".json") ||
		path == filepath.Join(session, "gitconfig") ||
		within(path, filepath.Join(session, "home")) || within(path, filepath.Join(session, "userhome")) || within(path, filepath.Join(session, "out")) {
		return false
	}
	// Check sibling sessions and runs before generic /tmp exemptions.
	if within(path, filepath.Dir(root)) {
		return !within(path, root)
	}
	return outside(path, root)
}

// outside reports whether p leaves root for a real place on this machine.
// A path whose top-level folder does not exist, such as an HTTP route or a
// comment marker in code written through a heredoc, is not a place.
func outside(p, root string) bool {
	if within(p, root) {
		return false
	}
	top, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	if top == "" {
		return false
	}
	if _, err := os.Stat("/" + top); err != nil && top != "Users" && top != "home" {
		return false
	}
	for _, a := range allowedRoots {
		if strings.HasPrefix(p+"/", a) {
			return false
		}
	}
	return true
}
