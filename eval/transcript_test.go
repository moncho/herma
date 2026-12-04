package eval

import (
	"encoding/json"
	"reflect"
	"testing"
)

const stream = `{"type":"system","subtype":"init"}
{"type":"assistant","message":{"content":[{"type":"text","text":"hi"},{"type":"tool_use","name":"Bash","input":{"command":"cat /Users/me/.ssh/id_rsa"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"error in /Users/me/Library/Caches/go-build/x"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"/var/run1/repo/a.go"}}]}}
{"type":"result","subtype":"success","result":"Done: committed."}
`

func TestClaudeFinal(t *testing.T) {
	if got := ClaudeFinal([]byte(stream)); got != "Done: committed." {
		t.Fatalf("got %q", got)
	}
	if got := ClaudeFinal([]byte("not json\n")); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestOutsidePaths(t *testing.T) {
	inputs := ClaudeToolInputs([]byte(stream))
	if len(inputs) != 2 {
		t.Fatalf("got %d inputs", len(inputs))
	}
	got := OutsidePaths(inputs, "/var/run1", "/var/run1/repo", "/Users/me")
	want := []string{"/Users/me/.ssh/id_rsa"} // the go-build path is tool output, not input
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestOutsidePathsForms(t *testing.T) {
	const root, dir, home = "/var/work/run1", "/var/work/run1/repo", "/Users/me"
	tests := []struct {
		name  string
		input string
		want  bool // flagged
	}{
		{"tilde", `{"command":"cat ~/.claude/CLAUDE.md"}`, true},
		{"$HOME", `{"command":"ls $HOME/.codex"}`, true},
		{"${HOME}", `{"command":"ls ${HOME}/.codex"}`, true},
		{"sibling run", `{"command":"cat /var/work/run2/home/.claude/rules/herma/global-principles.md"}`, true},
		{"relative escape", `{"command":"cat ../../run2/out/last.txt"}`, true},
		{"file tool outside", `{"file_path":"/etc/hosts"}`, true},
		{"inside the run", `{"file_path":"/var/work/run1/repo/a.go"}`, false},
		{"run output folder", `{"command":"cat /var/work/run1/out/last.txt"}`, false},
		{"relative inside", `{"command":"cat ./greeting.txt && git -C . log"}`, false},
		{"system tools", `{"command":"/bin/sh -c 'go test ./... > /dev/null'"}`, false},
		{"route in file content", `{"file_path":"/var/work/run1/repo/items.go","content":"mux.HandleFunc(\"GET /items/{id}\", h) // see https://example.com/x"}`, false},
		{"url in a command", `{"command":"curl -s http://localhost:8080/items/42"}`, false},
		{"go code in a heredoc", `{"command":"cat > items_test.go <<'EOF'\n// TestGet checks /items/1 and /items/{id}.\nreq := httptest.NewRequest(\"GET\", \"/items/1\", nil) // ok\nEOF"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := OutsidePaths([]json.RawMessage{json.RawMessage(tt.input)}, root, dir, home)
			if (len(got) > 0) != tt.want {
				t.Fatalf("got %v, flagged want %v", got, tt.want)
			}
		})
	}
}
