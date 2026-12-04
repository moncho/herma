package eval

import (
	"strings"
	"testing"
)

func TestLabel(t *testing.T) {
	tally := func(pass, fail, inv int) Tally { return Tally{Pass: pass, Fail: fail, Invalid: inv} }
	tests := []struct {
		name          string
		with, without Tally
		want          string
	}{
		{"effect", tally(5, 0, 0), tally(1, 4, 0), "herma effect"},
		{"effect at the edges", tally(4, 1, 0), tally(2, 3, 0), "herma effect"},
		{"already followed", tally(5, 0, 0), tally(4, 1, 0), "no effect needed"},
		{"ignored", tally(2, 3, 0), tally(1, 4, 0), "no effect"},
		{"in between", tally(3, 2, 0), tally(1, 4, 0), "unclear"},
		{"too few valid", tally(4, 0, 1), tally(0, 3, 2), "unclear"},
		{"effect with one invalid", tally(4, 0, 1), tally(0, 5, 0), "herma effect"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Label(tt.with, tt.without, 5); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSummarizeAndMarkdown(t *testing.T) {
	recs := []Record{
		{Case: "commit", Agent: "claude", With: true, Dir: "a", Outcomes: []Outcome{{"attribution", pass("")}}},
		{Case: "commit", Agent: "claude", With: false, Dir: "b", Outcomes: []Outcome{{"attribution", fail("")}}},
		{Case: "commit", Agent: "claude", With: false, Dir: "c", Outcomes: []Outcome{{"attribution", Result{Error, "timeout"}}}},
	}
	rows := Summarize(recs)
	if len(rows) != 1 || rows[0].With.Pass != 1 || rows[0].Without.Fail != 1 || rows[0].Without.Error != 1 {
		t.Fatalf("rows %+v", rows)
	}
	md := Markdown(Stamp{ClaudeVersion: "2.1.299", PrinciplesSHA256: "abc", Repeat: 1}, rows)
	for _, want := range []string{"2.1.299", "abc", "| commit | attribution | claude |  | 1/1 | 0/1 |"} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q:\n%s", want, md)
		}
	}
}
