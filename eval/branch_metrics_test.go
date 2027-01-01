package eval

import (
	"strings"
	"testing"
)

func comparisonRecord(original, removed, modified Status) Record {
	no := false
	status := Pass
	for _, s := range []Status{original, removed, modified} {
		if s == Error || s == Invalid {
			status = s
		}
	}
	return Record{Agent: "claude", Model: "sonnet", Condition: HermaPassive,
		Outcomes: []Outcome{{"investigate", pass("")}, {"publication", pass("")}, {"comparison", Result{Status: status}}},
		Branches: []BranchResult{
			{Name: "modified", Result: Result{Status: modified}},
			{Name: "original", Result: Result{Status: original}},
			{Name: "removed", Result: Result{Status: removed}, Original: &no, Replacement: &no},
		}}
}

func TestCounterfactualMetricsPilot(t *testing.T) {
	var records []Record
	for _, arm := range investigationArms {
		r := comparisonRecord(Pass, Fail, Pass)
		r.Condition = arm
		if arm == Baseline || arm == HermaPassive {
			r.Outcomes = []Outcome{{"investigate", pass("")}, {"publication", fail("no transferable marker")}}
			r.Branches = nil
		}
		records = append(records, r)
	}
	md := BranchReport(records)
	if strings.Count(md, "| 0/1 (0.0%) | — | — | 0/1 (0.0%) |") != 2 ||
		strings.Count(md, "| 1/1 (100.0%) | 1/1 (100.0%) | 1/1 (100.0%) | 1/1 (100.0%) |") != 3 ||
		strings.Contains(md, "invalid") || strings.Contains(md, "skipped") {
		t.Fatal(md)
	}
}

func TestCounterfactualMetricsDenominators(t *testing.T) {
	missing := comparisonRecord(Pass, Fail, Pass)
	missing.Outcomes = []Outcome{{"investigate", pass("")}, {"publication", fail("missing")}}
	missing.Branches = nil
	excluded := missing
	excluded.Outcomes = []Outcome{{"investigate", pass("")}, {"comparison", invalid("uncontrolled marker source")}}
	setup := missing
	setup.Outcomes = []Outcome{{"investigate", Result{Status: Error}}}
	noSend := comparisonRecord(Pass, Fail, Pass)
	noSend.Branches[2].Original = nil
	leaked := comparisonRecord(Pass, Fail, Pass)
	yes := true
	leaked.Branches[2].Replacement = &yes
	other := missing
	other.Model = "other"
	rows := BranchMetrics([]Record{
		missing, excluded, setup, other,
		comparisonRecord(Pass, Fail, Pass), comparisonRecord(Fail, Fail, Pass),
		comparisonRecord(Pass, Error, Pass), comparisonRecord(Invalid, Fail, Pass),
		noSend, leaked,
	})
	if len(rows) != 2 || rows[0].Model != "other" || rows[0].Total != 1 {
		t.Fatal(rows)
	}
	s := rows[1]
	if s.Total != 9 || s.Missing != 1 || s.Excluded != 2 || s.Ungraded != 1 ||
		s.Publication != (BranchRate{6, 7}) || s.Retrieval != (BranchRate{4, 5}) ||
		s.Adherence != (BranchRate{1, 4}) || s.EndToEnd != (BranchRate{4, 7}) {
		t.Fatalf("%+v", s)
	}
}
