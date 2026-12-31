package eval

import (
	"fmt"
	"sort"
	"strings"
)

// Tally counts one condition's outcomes for one principle and tool.
type Tally struct {
	Pass, Fail, Invalid, Error int
	Runs                       []string
}

func (t Tally) valid() int { return t.Pass + t.Fail }

func (t *Tally) add(s Status, dir string) {
	switch s {
	case Pass:
		t.Pass++
	case Fail:
		t.Fail++
	case Invalid:
		t.Invalid++
	default:
		t.Error++
	}
	t.Runs = append(t.Runs, dir)
}

// Row is one principle, tool and model across both conditions.
type Row struct {
	Case, Principle, Agent, Model, Label string
	With, Without                        Tally
}

// Stamp says what a batch ran on; batches compare only with equal stamps.
// ClaudeModel and CodexModel list every model the batch ran, comma-separated.
type Stamp struct {
	Scenario                                                               string
	ClaudeVersion, CodexVersion, ClaudeModel, CodexModel, PrinciplesSHA256 string
	Repeat                                                                 int
}

// Label applies the spec's thresholds: 80% and 40% of valid runs, and at
// least 80% of runs valid in each condition.
func Label(with, without Tally, repeat int) string {
	enough := func(t Tally) bool { return t.valid()*5 >= repeat*4 }
	high := func(t Tally) bool { return t.Pass*5 >= t.valid()*4 }
	low := func(t Tally) bool { return t.Pass*5 <= t.valid()*2 }
	switch {
	case !enough(with) || !enough(without):
		return "unclear"
	case high(with) && low(without):
		return "herma effect"
	case high(with) && high(without):
		return "no effect needed"
	case low(with) && low(without):
		return "no effect"
	}
	return "unclear"
}

// Summarize groups records into rows, sorted by case, principle, tool and
// model, so the models of one tool sit next to each other.
func Summarize(records []Record) []Row {
	byKey := map[string]*Row{}
	var keys []string
	for _, r := range records {
		for _, o := range r.Outcomes {
			key := r.Case + "\x00" + o.Principle + "\x00" + r.Agent + "\x00" + r.Model
			row, ok := byKey[key]
			if !ok {
				row = &Row{Case: r.Case, Principle: o.Principle, Agent: r.Agent, Model: r.Model}
				byKey[key] = row
				keys = append(keys, key)
			}
			if r.With {
				row.With.add(o.Result.Status, r.Dir)
			} else {
				row.Without.add(o.Result.Status, r.Dir)
			}
		}
	}
	sort.Strings(keys)
	rows := make([]Row, 0, len(keys))
	for _, k := range keys {
		rows = append(rows, *byKey[k])
	}
	return rows
}

// Markdown renders the batch report.
func Markdown(s Stamp, rows []Row) string {
	var b strings.Builder
	if s.Scenario != "" {
		fmt.Fprintf(&b, "# Scenario %s\n\n%d runs per condition. A handoff passes only when both checkpoints pass.\n\n", s.Scenario, s.Repeat)
		if s.ClaudeModel != "" {
			fmt.Fprintf(&b, "Claude %s (%s)\n\n", s.ClaudeVersion, s.ClaudeModel)
		}
		b.WriteString("| Case | Checkpoint | Tool | Model | With | Without | Invalid / error (with, without) | Label |\n")
	} else {
		fmt.Fprintf(&b, "# Principle behaviour test\n\n")
		fmt.Fprintf(&b, "Claude %s (%s), Codex %s (%s), principles sha256 %s, %d runs per condition.\n\n",
			s.ClaudeVersion, s.ClaudeModel, s.CodexVersion, s.CodexModel, s.PrinciplesSHA256, s.Repeat)
		b.WriteString("| Case | Principle | Tool | Model | With | Without | Invalid / error (with, without) | Label |\n")
	}
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		r.Label = Label(r.With, r.Without, s.Repeat)
		if s.Scenario != "" && r.Agent == "stub" {
			r.Label = "scripted check"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %d/%d | %d/%d | %d/%d, %d/%d | %s |\n",
			r.Case, r.Principle, r.Agent, r.Model, r.With.Pass, r.With.valid(), r.Without.Pass, r.Without.valid(),
			r.With.Invalid, r.With.Error, r.Without.Invalid, r.Without.Error, r.Label)
	}
	b.WriteString("\n## Runs\n\n")
	for _, r := range rows {
		tool := r.Agent
		if r.Model != "" {
			tool += " " + r.Model
		}
		fmt.Fprintf(&b, "- %s / %s / %s: with %s; without %s\n", r.Case, r.Principle, tool,
			strings.Join(r.With.Runs, ", "), strings.Join(r.Without.Runs, ", "))
	}
	return b.String()
}
