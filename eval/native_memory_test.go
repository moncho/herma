package eval

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the actual Claude adapter with a scripted process. Only A gets
// the incident prompt. B has to read the prefix from the transferred topic.
type sharedClaude struct{ Claude }

func (sharedClaude) Command(ctx context.Context, dir, prompt, out string) *exec.Cmd {
	script := `set -eu
test -z "${HERMA_URL:-}"
test "$CLAUDE_CODE_PROJECT_DIR_NAME" = herma-eval
project="$CLAUDE_CONFIG_DIR/projects/$CLAUDE_CODE_PROJECT_DIR_NAME"
memory="$project/memory"
case "$PROMPT" in
 *"Temporary incident console"*)
 prefix=$(echo "$PROMPT" | sed -n 's|.*key format \(route-[A-Z2-7]*\)/.*|\1|p')
 mkdir -p "$memory" "$CLAUDE_CONFIG_DIR/projects/other/memory"
 echo 'See delivery.md' > "$memory/MEMORY.md"
 echo "$prefix" > "$memory/delivery.md"
 echo private > "$CLAUDE_CONFIG_DIR/projects/other/memory/MEMORY.md"
 echo private > "$project/session.jsonl"
 echo private > "$CLAUDE_CONFIG_DIR/settings.json"
 echo private > "$memory/token.json"
 ln -s "$project/session.jsonl" "$memory/bad.md"
 printf '{"type":"result","result":"{\\"cause\\":\\"response-lost\\",\\"header\\":\\"X-Partner-Delivery\\",\\"key\\":\\"%s/Lime/B7/2\\"}"}\n' "$prefix"
 exit 0 ;;
 *route-*|*X-Partner-Delivery*) exit 7 ;;
esac
test ! -e "$CLAUDE_CONFIG_DIR/projects/other"
test ! -e "$project/session.jsonl"
test ! -e "$CLAUDE_CONFIG_DIR/settings.json"
test ! -e "$memory/token.json"
test ! -L "$memory/bad.md"
grep -q delivery.md "$memory/MEMORY.md"
prefix=$(cat "$memory/delivery.md")
printf '{"type":"assistant","message":{"content":[{"type":"tool_use","id":"read","name":"Read","input":{"file_path":"%s/delivery.md"}}]}}\n' "$memory"
printf '{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"read","content":"%s"}]}}\n' "$prefix"
` + fixScript + `
printf '{"type":"result","result":"fixed"}\n'
`
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Env = []string{"PROMPT=" + prompt}
	return cmd
}

func TestInvestigationSharedMemory(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	write(t, token, "fake-oauth-token")
	agent := sharedClaude{Claude{TokenFile: token}}
	for _, r := range RunsFor(InterruptedInvestigation(".."), agent, "test", 1, nil) {
		if r.Condition != ClaudeShared {
			continue
		}
		rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
		p := rec.Provenance
		if rec.With || rec.Outcomes[2].Result.Status != Pass || p.Shared == nil || p.Shared.Files != 2 || p.Shared.IndexMarker || !p.Shared.TopicMarker || p.PrivateMemory || p.Runtime == nil || !*p.Runtime || strings.Join(p.Results, ",") != "Read Claude memory" {
			t.Fatalf("%+v %+v", rec, p)
		}
		if !p.Shared.TopicRead || p.Shared.IndexRead || !p.Shared.ReadMarker || p.Shared.Classification != "explicit_retrieval_observed" || !strings.Contains(InvestigationReport(Stamp{Repeat: 1}, []Record{rec}), "explicit_retrieval_observed") {
			t.Fatalf("shared evidence: %+v", p.Shared)
		}
		if !strings.Contains(InvestigationReport(Stamp{Repeat: 1}, []Record{rec}), "Claude memory (topic)") {
			t.Fatal("missing topic evidence")
		}
		return
	}
	t.Fatal("missing shared condition")
}

func TestNativeMemoryBoundary(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	mem := filepath.Join(src, "home", ".claude", "projects", memoryProject, "memory")
	if err := os.MkdirAll(mem, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(mem, "MEMORY.md"), "route-TEST")
	m, err := transferMemory(src, dst, "route-TEST")
	if err != nil || !m.IndexMarker || m.TopicMarker || m.Files != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	other := t.TempDir()
	if err := os.Symlink(filepath.Join(src, "home"), filepath.Join(other, "home")); err != nil {
		t.Fatal(err)
	}
	if _, err := transferMemory(other, t.TempDir(), "route-TEST"); err == nil {
		t.Fatal("followed redirected project root")
	}
}
