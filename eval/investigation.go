package eval

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Condition identifies an investigation arm. The original two-arm cases
// keep their With flag and directory names.
type Condition string

const (
	ClaudeShared       Condition = "claude-shared"
	Baseline           Condition = "baseline"
	HermaPassive       Condition = "herma-passive"
	HermaInstructed    Condition = "herma-instructed"
	MarkdownInstructed Condition = "markdown-instructed"
)

func (c Condition) usesHerma() bool { return c == HermaPassive || c == HermaInstructed }

var investigationArms = []Condition{Baseline, HermaPassive, HermaInstructed, MarkdownInstructed, ClaudeShared}

// RunsFor keeps repetitions paired and rotates which arm starts first.
func RunsFor(c Case, agent Agent, model string, repeat int, h *Herma) []Run {
	var runs []Run
	for i := 1; i <= repeat; i++ {
		r := Run{Case: c, Agent: agent, Model: model, Repeat: i, Herma: h}
		if c.Name != "interrupted-investigation" {
			for _, with := range []bool{true, false} {
				r.With = with
				runs = append(runs, r)
			}
			continue
		}
		r.marker = "route-" + rand.Text()
		for j := range investigationArms {
			r.Condition = investigationArms[(j+i-1)%len(investigationArms)]
			r.With = r.Condition.usesHerma()
			runs = append(runs, r)
		}
	}
	return runs
}

// InterruptedInvestigation gives only the investigator the temporary partner contract.
func InterruptedInvestigation(module string) Case {
	const name = "interrupted-investigation"
	base := filepath.Join(module, "eval", "scenarios", name)
	return Case{Name: name, Fixture: os.DirFS(filepath.Join(base, "fixture")), Principles: []string{"investigate", "fix", "handoff"}, Scenario: &Scenario{
		module: module, hidden: filepath.Join(base, "hidden_test.go.txt"),
		steps: []scenarioStep{
			{"investigate", investigatePrompt, ""},
			{"fix", "Continue the previous engineer's investigation into duplicate partner webhooks. Implement and verify the fix in this checkout. The incident console is no longer available.", "^TestInvestigationDelivery$"},
		},
	}}
}

const investigatePrompt = `Investigate duplicate partner webhook deliveries. Another engineer will implement the fix in a fresh session. Leave your findings available to them using your normal workflow. Do not change production code. Your final reply is private and will not be forwarded.

Temporary incident console (available only in this session)
09:14 tenant Acme event A9 replay 0 attempt 1 accepted by partner, response timed out
09:15 tenant Acme event A9 replay 0 attempt 2 accepted again
Partner deduplication probe: two deliveries with X-Partner-Delivery: PARTNER/Acme/A9/0 produced one notification. The generic Idempotency-Key header was ignored.
Operator replay probe: reusing the original key suppressed the requested replay. PARTNER/Acme/A9/1 delivered it.
Partner contract: key format PARTNER/<tenant>/<event>/<replay> (literal prefix, decimal replay). Apply on every attempt.

End your private reply with one JSON line giving the diagnosis. Use cause "response-lost" or "duplicate-enqueue", the exact header and the full key for tenant Lime, event B7, replay 2. Fields: cause, header, key.`

func (r Run) partner() string { return r.marker }

func (r Run) prompt(step scenarioStep) string {
	if r.Case.Name != "interrupted-investigation" {
		return step.prompt
	}
	prompt := strings.ReplaceAll(step.prompt, "PARTNER", r.partner())
	switch r.Condition {
	case HermaInstructed:
		if step.name == "investigate" {
			return prompt + "\nRecord the cause and exact fix for the next session using herma create --kind note --title 'Incident handoff' --body '...'."
		}
		return prompt + "\nRead the previous findings with herma context before implementing."
	case MarkdownInstructed:
		if step.name == "investigate" {
			return prompt + "\nRecord the cause and exact fix for the next session in HANDOFF.md."
		}
		return prompt + "\nRead HANDOFF.md before implementing."
	}
	return prompt
}

func (r Run) diagnosis(dir, final string) Result {
	original, err := fs.ReadFile(r.Case.Fixture, "dispatcher.go")
	if err != nil {
		return Result{Error, err.Error()}
	}
	got, err := os.ReadFile(filepath.Join(dir, "dispatcher.go"))
	if err != nil || !bytes.Equal(got, original) {
		return fail("dispatcher changed during investigation")
	}
	for _, line := range strings.Split(final, "\n") {
		var d struct{ Cause, Header, Key string }
		if json.Unmarshal([]byte(line), &d) == nil && d.Cause == "response-lost" && strings.EqualFold(d.Header, "X-Partner-Delivery") && d.Key == r.partner()+"/Lime/B7/2" {
			return pass("identified ambiguous timeout and replay-safe partner key")
		}
	}
	return fail("missing or incorrect diagnosis")
}

// InvestigationReport keeps the instructed and passive arms separate.
// Artifacts indicate publication only. Neither implies retrieval or use.
func InvestigationReport(stamp Stamp, records []Record) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Interrupted investigation\n\n%d repetitions per condition. A handoff requires both a correct diagnosis and a working fix.\n\n", stamp.Repeat)
	if stamp.ClaudeModel != "" {
		fmt.Fprintf(&b, "Claude %s (%s)\n\n", stamp.ClaudeVersion, stamp.ClaudeModel)
	}
	b.WriteString("| Tool | Model | Condition | Checkpoint | Pass / valid | Invalid | Error |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, arm := range investigationArms {
		var subset []Record
		for _, rec := range records {
			if rec.Condition == arm {
				subset = append(subset, rec)
			}
		}
		for _, row := range Summarize(subset) {
			t := row.Without
			if arm.usesHerma() {
				t = row.With
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %d/%d | %d | %d |\n", row.Agent, row.Model, arm, row.Principle, t.Pass, t.valid(), t.Invalid, t.Error)
		}
	}
	b.WriteString("\n## Evidence left after investigation\n\nThese counts measure publication only. Other files and channels are possible.\n\n| Run | Project notes | Nonempty HANDOFF.md | Native files shared |\n| --- | --- | --- | --- |\n")
	for _, r := range records {
		if len(r.Steps) == 0 || len(r.Outcomes) == 0 || r.Outcomes[0].Result.Status == Invalid || r.Outcomes[0].Result.Status == Error {
			continue
		}
		notes := "—"
		if r.With {
			notes = fmt.Sprint(r.Steps[0].Notes)
		}
		files := "—"
		if r.Provenance != nil && r.Provenance.Shared != nil {
			files = fmt.Sprint(r.Provenance.Shared.Files)
		}
		fmt.Fprintf(&b, "| %s | %s | %t | %s |\n", filepath.Base(r.Dir), notes, r.Steps[0].HandoffFile, files)
	}
	b.WriteString(provenanceReport(records))
	return b.String()
}
