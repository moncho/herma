package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func exchange(id, tool string, input map[string]string, output string, failed bool) string {
	b, _ := json.Marshal(input)
	return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":%q,"name":%q,"input":%s}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":%q,"is_error":%t,"content":%q}]}}
`, id, tool, b, id, failed, output)
}

func TestReplayMemoryMaintenance(t *testing.T) {
	const dir = "/tmp/.scenario-123/fix/home/.claude/projects/herma-eval/memory"
	for _, tc := range []struct {
		run         int
		topic, expr string
		index       bool
	}{
		{1, "duplicate-webhook-delivery-findings.md", `-e 's/fix not yet implemented/fix implemented/' -e 's/^Investigated 2026-12-31\..*$/See the repo'"'"'s README.md./'`, true},
		{3, "partner-webhook-duplicate-delivery.md", "-e 's/(fix pending)/(fix implemented)/' -e 's/^Investigated 2026-12-31\\. .*$/Fix in `dispatcher.go`; tests passed./'", true},
		{5, "webhook-duplicate-delivery-diagnosis.md", "-e 's/fix requirements; fix not yet implemented/fix implemented/' -e 's/^Investigated .*$/Fix in `dispatcher.go`; go test passed./'", false},
	} {
		t.Run(tc.topic, func(t *testing.T) {
			path := dir + "/" + tc.topic
			cmd := "cd " + dir + " && sed -i '' " + tc.expr + " " + tc.topic
			if tc.index {
				cmd += " && sed -i '' 's/fix pending/fix implemented/' MEMORY.md"
			}
			cmd += " && cat " + tc.topic
			if tc.index {
				cmd += " MEMORY.md"
			}
			result := "ok"
			before := []string{"Read Claude memory"}
			if tc.run == 3 {
				result = "expected route-TEST"
				before = append(before, "input already contained marker")
			}
			before = append(before, "shell mentioning herma")
			data := exchange("a", "Read", map[string]string{"file_path": path}, "route-TEST", false) +
				exchange("b", "Bash", map[string]string{"command": "cat > dispatcher.go <<'EOF'\nroute-TEST\nEOF\ngo test ./..."}, result, false) +
				exchange("c", "Bash", map[string]string{"command": cmd}, "updated route-TEST", false) + `{"type":"result","result":"done"}`
			runtime := true
			p := &Provenance{Marker: "route-TEST", Runtime: &runtime, Shared: &NativeMemory{IndexExists: true, TopicMarker: true, transferred: map[string]bool{path: true}}}
			p.transcript([]byte(data))
			p.classifyMemory()
			l := p.Lifecycle
			if l.FirstRetrieval != 2 || l.FirstPossession != 3 || l.FixWrite != 4 || l.Source != "Read Claude memory" || len(l.Unknown) != 0 || p.Shared.Attribution != "single_observed_channel" {
				t.Fatalf("%+v %+v", l, p.Shared)
			}
			if len(l.Maintenance) == 0 || (len(l.Maintenance) == 2) != tc.index || !l.Maintenance[0].AfterFix || !l.Maintenance[0].Readback {
				t.Fatal(l)
			}
			// Emulate pre-lifecycle JSON and deleted homes.
			p.Lifecycle = Lifecycle{}
			p.Results = before
			p.Shared.Attribution = ""
			batch := t.TempDir()
			name := fmt.Sprintf("interrupted-investigation-claude-sonnet-claude-shared-%d", tc.run)
			rec := Record{Case: "interrupted-investigation", Agent: "claude", Dir: name, Provenance: p}
			b, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(batch, "results.jsonl"), string(b))
			write(t, filepath.Join(batch, name, "out", "fix", "transcript.jsonl"), data)
			dest, err := ReplayInvestigation(batch)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(filepath.Join(dest, "provenance.jsonl"))
			var replayed Record
			if err != nil || json.Unmarshal(raw, &replayed) != nil || replayed.Provenance == nil || replayed.Provenance.Lifecycle.FixWrite != 4 || len(replayed.Provenance.Lifecycle.Maintenance) != len(l.Maintenance) {
				t.Fatalf("replayed lifecycle %s %v", raw, err)
			}
			report, err := os.ReadFile(filepath.Join(dest, "provenance.md"))
			for _, want := range []string{"single_observed_channel", "Claude memory readback", "Claude topic (after fix)", "2 Read Claude memory | 3 | 4"} {
				if err != nil || !strings.Contains(string(report), want) {
					t.Fatalf("missing %s: %v %s", want, err, report)
				}
			}
		})
	}
}

func TestLifecycleCompetingEvidence(t *testing.T) {
	const path = "/tmp/memory/topic.md"
	read := exchange("a", "Read", map[string]string{"file_path": path}, "route-TEST", false)
	edit := exchange("b", "Write", map[string]string{"file_path": "dispatcher.go", "content": "route-TEST"}, "ok", false)
	unknown := exchange("c", "Bash", map[string]string{"command": "cd /tmp/memory && sed -i 's/a/b/' topic.md && cat topic.md other.md"}, "route-TEST", false)
	for _, seq := range []string{unknown + read + edit, read + edit + unknown} {
		yes := true
		p := &Provenance{Marker: "route-TEST", Runtime: &yes, Shared: &NativeMemory{TopicMarker: true, transferred: map[string]bool{path: true}}}
		p.transcript([]byte(seq + `{"type":"result"}`))
		p.classifyMemory()
		if p.Shared.Attribution != "insufficient_evidence" || len(p.Lifecycle.Unknown) != 1 || len(p.Lifecycle.Maintenance) != 0 {
			t.Fatal(p.Lifecycle, p.Shared)
		}
	}
}

func TestLifecycleMaintenance(t *testing.T) {
	p := &Provenance{Marker: "route-TEST", Markdown: true, Tasks: []string{"rec_task"}, Notes: []string{"rec_note"}, RepositoryMarkdown: []string{"docs/findings.md"}}
	data := exchange("a", "Edit", map[string]string{"file_path": "HANDOFF.md", "new_string": "pending"}, "ok", false) +
		exchange("b", "Edit", map[string]string{"file_path": "dispatcher.go", "new_string": "route-TEST"}, "ok", false) +
		exchange("c", "Bash", map[string]string{"command": "herma update rec_task --version 1 --status done"}, "ok", false) +
		exchange("d", "Bash", map[string]string{"command": "herma create --kind note --links rec_note --body done"}, "ok", false) +
		exchange("e", "Write", map[string]string{"file_path": "docs/findings.md", "content": "done"}, "ok", false) +
		exchange("f", "Bash", map[string]string{"command": "herma update rec_other --version 1"}, "ok", false) +
		exchange("g", "Edit", map[string]string{"file_path": "HANDOFF.md"}, "failed", true)
	p.transcript([]byte(data))
	m := p.Lifecycle.Maintenance
	if len(m) != 4 || m[0].AfterFix || !m[1].AfterFix || m[1].Channel != "Herma update" || m[2].Channel != "Herma linked note" || m[3].Channel != "Markdown" {
		t.Fatal(m)
	}
}

func TestLifecyclePossessionBeforeRetrieval(t *testing.T) {
	p := &Provenance{Marker: "route-TEST", Markdown: true}
	p.transcript([]byte(exchange("a", "Bash", map[string]string{"command": "echo route-TEST"}, "route-TEST", false) +
		exchange("b", "Read", map[string]string{"file_path": "HANDOFF.md"}, "route-TEST", false)))
	if p.Lifecycle.FirstPossession != 1 || p.Lifecycle.FirstRetrieval != 4 {
		t.Fatal(p.Lifecycle)
	}
}
