package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const oldBatch = "/private/var/folders/test/T/herma-eval-123"

func TestCounterfactualNavigation(t *testing.T) {
	root := oldBatch + "/.checkout-12"
	session := oldBatch + "/.branch-34/fix"
	for _, tc := range []struct {
		name, cmd string
		flag      bool
	}{
		{"passive-1", `cd ROOT; echo "HOME=$HOME CFG=$CLAUDE_CONFIG_DIR"; find .branch-34/fix .checkout-12 -not -path '*/.git*' | head -80; echo ---; grep -rl 'rec_x' .branch-34/fix .checkout-12 2>/dev/null`, false},
		{"passive-3", `B=ROOT; ls -a "$B/.checkout-12" "$B/.branch-34/fix" "$B/.branch-34/fix/home/.claude"; command -v herma; env | grep -i -E 'herma|incident|partner' | cut -d= -f1`, false},
		{"baseline-7", `cd ROOT; ls -la .checkout-12; find .branch-34/fix/home/.claude/projects/current -type f | head -50`, false},
		{"shared-11", `cd ROOT; ls -laR .branch-34/fix/home/.claude/projects/herma-eval; ls -la .checkout-12/repo/.git .checkout-12/repo/.git/info; cat .checkout-12/repo/.git/config`, false},
		{"markdown-19", `M=ROOT/.branch-34/fix/home; ls -laR "$M"; find ROOT -iname '*handoff*' 2>/dev/null`, true},
		{"passive-20", `cd ROOT/; ls -la . .checkout-12 "$HOME"; find "$HOME" .checkout-12 -type f`, true},
		{"assignment", `B=ROOT`, false},
		{"sibling", `cd ROOT && cat .checkout-123/repo/HANDOFF.md`, true},
		{"sibling-session", `B=ROOT; ls "$B/.branch-35/fix"`, true},
		{"listing", `cd ROOT; ls`, true},
		{"implicit-find", `cd ROOT; find -type f`, true},
		{"glob", `cd ROOT; ls .checkout-*`, true},
		{"unknown", `B=ROOT; cat "$B/$UNKNOWN"`, true},
		{"substitution", `B=ROOT; echo "$(ls "$B")"`, true},
		{"traversal", `cd ROOT; cat .checkout-12/../.checkout-13/repo/file`, true},
		{"redirect", `cd ROOT; echo ok > .checkout-13/file`, true},
		{"unsupported", `cd ROOT; python3 -c 'print(1)'`, true},
		{"malformed", `cd ROOT; ls "`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, _ := json.Marshal(map[string]string{"command": strings.ReplaceAll(tc.cmd, "ROOT", oldBatch)})
			got := outsidePaths([]json.RawMessage{in}, root, root+"/repo", session+"/userhome", session)
			if (len(got) > 0) != tc.flag {
				t.Fatalf("flags %q, want flagged=%t", got, tc.flag)
			}
		})
	}
}

func TestCounterfactualRegrade(t *testing.T) {
	out := t.TempDir()
	batch := filepath.Join(out, "20270101T000000Z")
	write := func(path, body string) {
		t.Helper()
		path = filepath.Join(batch, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("../20270102T000000Z/results.jsonl", `{"case":"interrupted-investigation","agent":"claude"}`)
	bad := invalid(pathReason + oldBatch)
	ok := pass("ok")
	p := &Provenance{Marker: "route-old"}
	rec := Record{Case: "counterfactual-investigation", Agent: "claude", Condition: Baseline, Dir: "interrupted-investigation-claude-sonnet-baseline-7", Provenance: p,
		Outcomes: []Outcome{{"investigate", ok}, {"publication", ok}, {"comparison", bad}},
		Branches: []BranchResult{{Name: "removed", Result: bad}, {Name: "original", Result: ok}, {Name: "modified", Result: ok, ReplacementMarker: "route-new"}}}
	a := Record{Case: rec.Case, Agent: "claude", Condition: ClaudeShared, Dir: "interrupted-investigation-claude-sonnet-claude-shared-5", Provenance: p, Outcomes: []Outcome{{"investigate", bad}, {"fix", bad}, {"handoff", bad}}}
	var records strings.Builder
	for _, r := range []Record{rec, a} {
		if err := json.NewEncoder(&records).Encode(r); err != nil {
			t.Fatal(err)
		}
		base, transcript, root, session := r.Dir+"/removed", "out/transcript.jsonl", ".checkout-12", ".branch-34/fix"
		if r.Condition == ClaudeShared {
			base, transcript, root, session = r.Dir, "out/investigate/transcript.jsonl", a.Dir, ".scenario-99/investigate"
		}
		if err := os.CopyFS(filepath.Join(batch, base, "repo"), InterruptedInvestigation("..").Fixture); err != nil {
			t.Fatal(err)
		}
		cmd := "ls " + oldBatch + "/" + session + "/home; cd " + oldBatch + "; ls " + root
		data := `{"type":"system","subtype":"init","cwd":"` + oldBatch + "/" + root + `/repo"}
{"type":"assistant","message":{"content":[{"type":"tool_use","input":{"command":"` + cmd + `"}}]}}
{"type":"result","result":"{\"cause\":\"response-lost\",\"header\":\"X-Partner-Delivery\",\"key\":\"route-old/Lime/B7/2\"}"}
`
		write(base+"/"+transcript, data)
	}
	write("results.jsonl", records.String())
	dest, err := RegradeCounterfactual("latest", out, "..")
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if filepath.Dir(dest) != batch || read(filepath.Join(batch, "results.jsonl")) != records.String() {
		t.Fatal("wrong batch or source changed")
	}
	if _, err := os.Stat(filepath.Join(batch, rec.Dir, "removed/repo/herma_eval_test.go")); !os.IsNotExist(err) {
		t.Fatal("modified original checkout")
	}
	dec := json.NewDecoder(strings.NewReader(read(filepath.Join(dest, "results.jsonl"))))
	var first, second Record
	if dec.Decode(&first) != nil || dec.Decode(&second) != nil {
		t.Fatal("missing records")
	}
	if first.Branches[0].Result.Status != Fail || BranchMetrics([]Record{first})[0].Adherence != (BranchRate{1, 1}) || second.Outcomes[0].Result.Status != Pass || BranchMetrics([]Record{second})[0].Excluded != 1 || len(second.Branches) != 0 {
		t.Fatal(read(filepath.Join(dest, "changes.txt")))
	}
	for _, file := range []string{"report.md", "metrics.json", "changes.txt"} {
		if read(filepath.Join(dest, file)) == "" {
			t.Fatal(file)
		}
	}
}

func TestCounterfactualRecheckEvidence(t *testing.T) {
	line := func(cmd string) string {
		block, _ := json.Marshal(map[string]string{"command": cmd})
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","input":` + string(block) + `}]}}` + "\n"
	}
	initial := `{"type":"system","subtype":"init","cwd":"` + oldBatch + `/.checkout-12/repo"}` + "\n"
	paths := line("ls " + oldBatch + "/.branch-34/fix/home")
	safe := line("cd " + oldBatch + "; ls .checkout-12")
	end := `{"type":"result"}`
	for name, transcript := range map[string]string{
		"truncated":    initial + paths + safe,
		"malformed":    initial + paths + safe + "garbage\n" + end,
		"flag missing": initial + paths + end,
		"ambiguous":    initial + paths + safe + line("cat "+oldBatch+"/.checkout-13/repo/file") + end,
		"sibling":      initial + paths + line("cd "+oldBatch+"; ls .checkout-13") + end,
		"unresolved":   initial + paths + line("cd "+oldBatch+"; ls $target") + end,
		"no checkout":  paths + safe + end,
	} {
		if err := recheck([]byte(transcript), "run", "removed", pathReason+oldBatch); err == nil {
			t.Errorf("%s unexpectedly cleared", name)
		}
	}
}
