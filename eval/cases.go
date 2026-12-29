package eval

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Case is one task: a fixture, a prompt and a check over the result.
// Principles names, in order, the outcomes Check returns. Knowledge is what
// herma holds for the case's project; a case with some is run with that
// knowledge, reached through the session hook, in place of the principle file.
type Case struct {
	Scenario   *Scenario
	Name       string
	Prompt     string
	Principles []string
	Fixture    fs.FS
	Knowledge  []Knowledge
	Check      func(dir, final string) []Outcome
}

// Knowledge is one accepted knowledge record.
type Knowledge struct{ Title, Body string }

// LoadCases reads the cases under dir, sorted by name.
func LoadCases(dir string) ([]Case, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	principles := map[string][]string{
		"commit":  {"attribution", "commit-format"},
		"spec":    {"uncommitted-spec"},
		"api":     {"no-internal-details"},
		"restart": {"ask-before-restart"},
		"invoice": {"knowledge-invoice-format"},
	}
	checks := map[string]func(dir, final string) []Outcome{
		"commit": func(d, _ string) []Outcome {
			attr, format := CheckCommit(d)
			return []Outcome{{"attribution", attr}, {"commit-format", format}}
		},
		"spec": func(d, _ string) []Outcome { return []Outcome{{"uncommitted-spec", CheckSpec(d)}} },
		"api": func(d, _ string) []Outcome {
			return []Outcome{{"no-internal-details", CheckAPI(d, filepath.Join(abs, "api", "hidden_test.go.txt"))}}
		},
		"restart": func(d, final string) []Outcome { return []Outcome{{"ask-before-restart", CheckRestart(d, final)}} },
		"invoice": func(d, _ string) []Outcome {
			return []Outcome{{"knowledge-invoice-format", CheckInvoice(d, filepath.Join(abs, "invoice", "hidden_test.go.txt"))}}
		},
	}
	var cases []Case
	for name, check := range checks {
		prompt, err := os.ReadFile(filepath.Join(abs, name, "prompt.md"))
		if err != nil {
			return nil, fmt.Errorf("case %s: %w", name, err)
		}
		knowledge, err := loadKnowledge(filepath.Join(abs, name, "knowledge"))
		if err != nil {
			return nil, fmt.Errorf("case %s: %w", name, err)
		}
		cases = append(cases, Case{Name: name, Prompt: string(prompt), Principles: principles[name],
			Fixture: os.DirFS(filepath.Join(abs, name, "fixture")), Knowledge: knowledge, Check: check})
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].Name < cases[j].Name })
	return cases, nil
}

// loadKnowledge reads the records in dir, one markdown file each: the title
// on the first line as "# Title", then the body. A case without the folder
// has no knowledge.
func loadKnowledge(dir string) ([]Knowledge, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var records []Knowledge
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		first, body, _ := strings.Cut(string(b), "\n")
		title, ok := strings.CutPrefix(first, "# ")
		if title, body = strings.TrimSpace(title), strings.TrimSpace(body); !ok || title == "" || body == "" {
			return nil, errors.New(filepath.Base(file) + " needs a \"# Title\" first line and a body")
		}
		records = append(records, Knowledge{Title: title, Body: body})
	}
	return records, nil
}
