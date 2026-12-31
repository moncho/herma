package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplayInvestigation(t *testing.T) {
	out := t.TempDir()
	batch := filepath.Join(out, "20261230T230000Z")
	control := filepath.Join(out, "20261230T232217Z")
	name := "interrupted-investigation-claude-sonnet-claude-shared-2"
	run := filepath.Join(batch, name)
	for _, dir := range []string{control, filepath.Join(run, "investigate"), filepath.Join(run, "out", "fix")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(control, "results.jsonl"), `{"case":"interrupted-handoff","agent":"claude"}`)
	original := `{"case":"interrupted-investigation","agent":"claude","dir":"/old/batch/` + name + `","provenance":{"marker":"route-TEST","runtime_marker":true,"other_channels":["file:INVESTIGATION.md"],"marked_tool_results":["Read Claude memory","shell mentioning herma"],"shared_claude_memory":{"topic_marker":true,"explicit_topic_read_observed":true,"explicit_read_returned_marker":true}}}`
	write(t, filepath.Join(batch, "results.jsonl"), original)
	write(t, filepath.Join(batch, "report.md"), "original")
	write(t, filepath.Join(run, "investigate", "INVESTIGATION.md"), "route-TEST")
	transcript := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"a","name":"Read","input":{"file_path":"/tmp/home/.claude/projects/herma-eval/memory/topic.md"}},{"type":"tool_use","id":"b","name":"Bash","input":{"command":"cat /tmp/herma-eval-5/` + name + `/repo/INVESTIGATION.md"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"route-TEST"},{"type":"tool_result","tool_use_id":"b","content":"route-TEST"}]}}
{"type":"result","result":"done"}`
	path := filepath.Join(run, "out", "fix", "transcript.jsonl")
	write(t, path, transcript)
	latest, err := LatestInvestigation(out)
	if err != nil || latest != batch {
		t.Fatalf("%s %v", latest, err)
	}
	dest, err := ReplayInvestigation(latest)
	if err != nil {
		t.Fatal(err)
	}
	check := func(path string, want string) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), want) {
			t.Fatalf("%s missing %q: %s %v", path, want, b, err)
		}
	}
	check(filepath.Join(dest, "provenance.md"), "explicit_retrieval_observed | true | multiple_channels")
	check(filepath.Join(dest, "changes.txt"), "Before  Read Claude memory, shell mentioning herma")
	check(filepath.Join(dest, "changes.txt"), "After   Read Claude memory, shell mentioning repository Markdown (INVESTIGATION.md)")
	write(t, path, strings.Replace(transcript, "topic.md", "MEMORY.md", 1))
	next, err := ReplayInvestigation(batch)
	if err != nil || next == dest {
		t.Fatalf("%s %v", next, err)
	}
	check(filepath.Join(next, "provenance.md"), "could not reconcile")
	check(filepath.Join(batch, "results.jsonl"), original)
	check(filepath.Join(batch, "report.md"), "original")
	write(t, path, "{")
	if _, err := ReplayInvestigation(batch); err == nil {
		t.Fatal("accepted corrupt transcript")
	}
	if _, err := ReplayInvestigation(control); err == nil {
		t.Fatal("accepted control")
	}
}

func TestReplayMissingArtifacts(t *testing.T) {
	dir := t.TempDir()
	for _, input := range []string{"", "bad json", `{"agent":"claude","case":"interrupted-investigation","dir":"interrupted-investigation-claude-test","provenance":{"marker":"route-TEST"}}`} {
		write(t, filepath.Join(dir, "results.jsonl"), input)
		if _, err := ReplayInvestigation(dir); err == nil {
			t.Fatal("accepted", input)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected output %v %v", entries, err)
	}
}
