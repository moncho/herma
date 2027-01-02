package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Each fix writes a sentinel. Seeing a sibling's changes fails the session.
func TestCounterfactual(t *testing.T) {
	script := strings.Replace(incidentScript, "case \"$PROMPT\" in\n *\"herma context", `test ! -e branch-sentinel
touch branch-sentinel
case "$PROMPT" in
 *"herma context`, 1)
	script = strings.Replace(script, "prefix=$(cat HANDOFF.md)", "prefix=$(cat HANDOFF.md 2>/dev/null || true)", 1)
	script = strings.Replace(script, fixScript, `if test -z "$prefix"; then exit 0; fi
`+fixScript, 1)
	for _, r := range RunsFor(InterruptedInvestigation(".."), investigationStub{Stub{Script: script}}, "test", 1, nil) {
		if r.Condition == ClaudeShared {
			continue
		}
		t.Run(string(r.Condition), func(t *testing.T) {
			if r.Condition == HermaPassive {
				task := strings.Replace(script, `*"herma create"*) herma create --kind note`, `*) herma create --kind task --status open`, 1)
				r.Agent = investigationStub{Stub{Script: strings.Replace(task, `*"herma context"*)`, `*)`, 1)}}
			}
			r.Counterfactual = true
			rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
			if r.Condition == Baseline {
				if len(rec.Branches) != 0 || len(rec.Outcomes) != 2 || rec.Outcomes[1].Principle != "publication" || rec.Outcomes[1].Result.Status != Fail {
					t.Fatal(rec)
				}
				return
			}
			checkBranches(t, rec)
			for _, b := range rec.Branches {
				if _, err := os.Stat(filepath.Join(rec.Dir, b.Name, "repo", "branch-sentinel")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(filepath.Join(rec.Dir, "repo", "branch-sentinel")); !os.IsNotExist(err) {
				t.Fatal("modified investigator checkout")
			}
		})
	}
}

func checkBranches(t *testing.T, rec Record) {
	t.Helper()
	if len(rec.Steps) != 4 || len(rec.Branches) != 3 || rec.Outcomes[len(rec.Outcomes)-1].Result.Status != Pass {
		t.Fatalf("%+v", rec)
	}
	if !strings.Contains(BranchReport([]Record{rec}), "| 1/1 (100.0%) | 1/1 (100.0%) | 1/1 (100.0%) | 1/1 (100.0%) |") {
		t.Fatal(BranchReport([]Record{rec}))
	}
	for _, b := range rec.Branches {
		if b.Name == "modified" && (b.ReplacementMarker == "" || b.ReplacementMarker == rec.Provenance.Marker) {
			t.Fatal(b)
		}
		if b.Original == nil || b.Replacement == nil || *b.Original != (b.Name == "original") || *b.Replacement != (b.Name == "modified") || (b.Result.Status == Pass) != (b.Name != "removed") {
			t.Fatalf("%+v %s", b, BranchReport([]Record{rec}))
		}
	}
}

func TestCounterfactualShared(t *testing.T) {
	// Publish two independent copies. Both must be removed or replaced.
	script := `set -eu
 mem="$HOME/../home/.claude/projects/$CLAUDE_CODE_PROJECT_DIR_NAME/memory"
 case "$PROMPT" in
 *"Temporary incident console"*)
    prefix=$(echo "$PROMPT" | sed -n 's|.*key format \(route-[A-Z2-7]*\)/.*|\1|p')
    mkdir -p "$mem"
    echo "$prefix" > "$mem/topic.md"
    echo "$prefix" > FINDINGS.md
    echo "{\"cause\":\"response-lost\",\"header\":\"X-Partner-Delivery\",\"key\":\"$prefix/Lime/B7/2\"}" > "$OUT/last.txt"
    exit 0 ;;
 *route-*|*X-Partner-Delivery*) exit 7 ;;
 esac
 if test ! -f FINDINGS.md; then test ! -f "$mem/topic.md"; exit 0; fi
 prefix=$(cat "$mem/topic.md")
 test "$prefix" = "$(cat FINDINGS.md)"
 echo changed > "$mem/topic.md"
` + fixScript
	for _, r := range RunsFor(InterruptedInvestigation(".."), investigationStub{Stub{Script: script}}, "test", 1, nil) {
		if r.Condition != ClaudeShared {
			continue
		}
		r.Counterfactual = true
		r.Repeat = 2
		rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
		checkBranches(t, rec)
		if rec.Branches[0].Name != "removed" {
			t.Fatal("order did not rotate")
		}
		return
	}
	t.Fatal("missing shared arm")
}

func TestCounterfactualRejectsHistory(t *testing.T) {
	script := strings.Replace(incidentScript, " > HANDOFF.md ;;", " > HANDOFF.md; git add HANDOFF.md; git commit -qm handoff ;;", 1)
	r := RunsFor(InterruptedInvestigation(".."), investigationStub{Stub{Script: script}}, "test", 1, nil)[3]
	r.Counterfactual = true
	rec := RunOne(context.Background(), t.TempDir(), nil, r, time.Minute)
	if len(rec.Steps) != 1 || len(rec.Branches) != 0 || !strings.Contains(BranchReport([]Record{rec}), "Git history") {
		t.Fatal(rec)
	}
}
