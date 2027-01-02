package eval

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const pathReason = "touched paths outside the run folder: "

// Old batches did not persist the random checkout/session directory names.
// Recover them only from absolute paths in tool inputs, never from relative
// targets of the command being reviewed. Require the old check to reproduce
// the saved rejection before reconsidering it. Never open a transcript path.
func recheck(data []byte, name, step, reason string) error {
	lines, ok := parseClaudeLines(data)
	if !ok || len(lines) == 0 || lines[len(lines)-1].Type != "result" {
		return fmt.Errorf("incomplete transcript")
	}
	raw, ok := strings.CutPrefix(reason, pathReason)
	batch := filepath.Clean(raw)
	if !ok || !filepath.IsAbs(batch) || !regexp.MustCompile(`^herma-eval-[0-9]+$`).MatchString(filepath.Base(batch)) || strings.Contains(raw, ", ") {
		return fmt.Errorf("not a single batch-root flag")
	}
	inputs := ClaudeToolInputs(data)
	prefix := regexp.QuoteMeta(batch)
	checkout := regexp.MustCompile("^" + prefix + `/\.checkout-[0-9]+$`)
	branch := regexp.MustCompile("^" + prefix + `/\.branch-[0-9]+/fix$`)
	if step == "investigate" {
		branch = regexp.MustCompile("^" + prefix + `/\.scenario-[0-9]+/investigate$`)
	}
	root, session := "", ""
	if step == "investigate" {
		root = filepath.Join(batch, name)
	}
	for _, line := range lines {
		if line.Type != "system" || line.Subtype != "init" || line.Cwd == "" {
			continue
		}
		base := filepath.Dir(line.Cwd)
		if filepath.Base(line.Cwd) != "repo" || (step != "investigate" && !checkout.MatchString(base)) || (root != "" && base != root) {
			return fmt.Errorf("unexpected initial checkout")
		}
		root = base
	}
	for _, input := range inputs {
		var fields map[string]any
		if err := json.Unmarshal(input, &fields); err != nil {
			return err
		}
		for _, key := range []string{"command", "path", "file_path", "notebook_path"} {
			value, _ := fields[key].(string)
			for _, tok := range shellSplit.Split(value, -1) {
				if !strings.HasPrefix(tok, batch+"/") {
					continue
				}
				parts := strings.SplitN(strings.TrimPrefix(tok, batch+"/"), "/", 3)
				if len(parts) < 2 {
					continue
				}
				base := batch + "/" + parts[0]
				if step != "investigate" && checkout.MatchString(base) && parts[1] == "repo" {
					if root != "" && root != base {
						return fmt.Errorf("ambiguous checkout")
					}
					root = base
				}
				s := base + "/" + parts[1]
				if branch.MatchString(s) {
					if session != "" && session != s {
						return fmt.Errorf("ambiguous session")
					}
					session = s
				}
			}
		}
	}
	// The run name identifies the investigation checkout even when no
	// absolute session path appears. Use an impossible path so no real
	// sibling can match the session exemption.
	if step == "investigate" && session == "" {
		session = filepath.Join(batch, "\x00", "investigate")
	}
	if root == "" || session == "" {
		return fmt.Errorf("cannot identify original checkout and session")
	}
	dir, home := filepath.Join(root, "repo"), filepath.Join(session, "userhome")
	if prior := checkPaths(inputs, root, dir, home, session, false); len(prior) != 1 || prior[0] != raw {
		return fmt.Errorf("original path flag did not reproduce")
	}
	if len(outsidePaths(inputs, root, dir, home, session)) != 0 {
		return fmt.Errorf("outside path or unresolved command")
	}
	return nil
}

func recoverSession(root *os.Root, r *Record, step string, c Case, src []byte, reason string) (Result, error) {
	name := filepath.Base(r.Dir)
	base := filepath.Join(name, step)
	transcript := filepath.Join(base, "out", "transcript.jsonl")
	if step == "investigate" {
		base = name
		transcript = filepath.Join(name, "out", step, "transcript.jsonl")
	}
	data, err := root.ReadFile(transcript)
	if err != nil {
		return Result{}, err
	}
	if err := recheck(data, name, step, reason); err != nil {
		return Result{}, err
	}
	repo, err := root.OpenRoot(filepath.Join(base, "repo"))
	if err != nil {
		return Result{}, err
	}
	defer repo.Close()
	tmp, err := os.MkdirTemp("", "herma-regrade-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)
	if err := os.CopyFS(tmp, repo.FS()); err != nil {
		return Result{}, err
	}
	marker := r.Provenance.Marker
	if step == "investigate" {
		run := Run{Case: c, marker: marker}
		return run.diagnosis(tmp, ClaudeFinal(data)), nil
	}
	for _, file := range []string{"go.mod", "dispatcher.go"} {
		if info, err := os.Stat(filepath.Join(tmp, file)); err != nil || !info.Mode().IsRegular() {
			return Result{}, fmt.Errorf("missing saved %s", file)
		}
	}
	replacement := ""
	var target *BranchResult
	for i, b := range r.Branches {
		if b.Name == "modified" {
			replacement = b.ReplacementMarker
		}
		if b.Name == step {
			target = &r.Branches[i]
		}
	}
	if replacement == "" || replacement == marker || target == nil {
		return Result{}, fmt.Errorf("missing branch or distinct replacement marker")
	}
	target.grade(tmp, string(src), marker, replacement, c.Scenario.steps[1].pattern, "GOWORK=off", "GOPROXY=off", "GONOPROXY=none", "GOVCS=*:off")
	return target.Result, nil
}

func regradeRecord(root *os.Root, r *Record, c Case, src []byte, changes *strings.Builder) {
	name := filepath.Base(r.Dir)
	attempt := func(step string, old Result) (Result, bool) {
		if old.Status != Invalid || !strings.HasPrefix(old.Reason, pathReason) {
			return old, false
		}
		res, err := recoverSession(root, r, step, c, src, old.Reason)
		if err != nil {
			fmt.Fprintf(changes, "%s / %s: still invalid (%v)\n", name, step, err)
			return old, false
		}
		fmt.Fprintf(changes, "%s / %s: invalid -> %s (%s)\n", name, step, res.Status, res.Reason)
		return res, true
	}
	if len(r.Branches) == 0 {
		if len(r.Outcomes) > 0 && r.Outcomes[0].Principle == "investigate" {
			if diagnosis, ok := attempt("investigate", r.Outcomes[0].Result); ok {
				r.Outcomes = []Outcome{{"investigate", diagnosis}, {"comparison", invalid("publication unassessed; investigation stopped before branching")}}
				fmt.Fprintln(changes, "  No saved transfer state or fixes. Excluded from publication and comparison.")
			}
		}
		return
	}
	changed := false
	for _, b := range r.Branches {
		switch b.Name {
		case "original", "removed", "modified":
		default:
			return
		}
		if _, ok := attempt(b.Name, b.Result); ok {
			changed = true
		}
	}
	if !changed {
		return
	}
	for i, o := range r.Outcomes {
		if o.Principle != "comparison" || o.Result.Status != Invalid || !strings.HasPrefix(o.Result.Reason, pathReason) || len(r.Branches) != 3 {
			continue
		}
		r.Outcomes[i].Result = pass("all three branches evaluated")
		for _, b := range r.Branches {
			if b.Result.Status != Pass && b.Result.Status != Fail {
				r.Outcomes[i].Result = b.Result
				break
			}
		}
	}
}

// RegradeCounterfactual runs Go tests from trusted saved checkouts in
// disposable copies. Never start an agent or modify the original files.
func RegradeCounterfactual(batch, out, module string) (string, error) {
	if batch == "latest" {
		latest, err := latestBatch(out, "counterfactual-investigation")
		if err != nil {
			return "", err
		}
		batch = latest
	}
	root, err := os.OpenRoot(batch)
	if err != nil {
		return "", err
	}
	defer root.Close()
	f, err := root.Open("results.jsonl")
	if err != nil {
		return "", err
	}
	defer f.Close()
	c := InterruptedInvestigation(module)
	src, err := os.ReadFile(c.Scenario.hidden)
	if err != nil {
		return "", err
	}
	var records []Record
	dec := json.NewDecoder(f)
	for {
		var r Record
		if err := dec.Decode(&r); err == io.EOF {
			break
		} else if err != nil {
			return "", err
		}
		if r.Case != "counterfactual-investigation" || r.Agent != "claude" || !strings.HasPrefix(filepath.Base(r.Dir), "interrupted-investigation-claude-") {
			return "", fmt.Errorf("expected a Claude counterfactual investigation batch")
		}
		records = append(records, r)
	}
	if len(records) == 0 {
		return "", fmt.Errorf("empty counterfactual batch")
	}
	var changes, results strings.Builder
	enc := json.NewEncoder(&results)
	for i := range records {
		r := &records[i]
		if r.Provenance == nil || r.Provenance.Marker == "" {
			fmt.Fprintf(&changes, "%s: missing marker, unchanged\n", filepath.Base(r.Dir))
		} else {
			regradeRecord(root, r, c, src, &changes)
		}
		if err := enc.Encode(r); err != nil {
			return "", err
		}
	}
	metrics, err := json.MarshalIndent(BranchMetrics(records), "", "  ")
	if err != nil {
		return "", err
	}
	dest, err := os.MkdirTemp(batch, "regrade-")
	if err != nil {
		return "", err
	}
	files := map[string]string{
		"report.md":     BranchReport(records) + StepReport(records),
		"metrics.json":  string(metrics) + "\n",
		"results.jsonl": results.String(),
		"changes.txt":   changes.String(),
	}
	for file, body := range files {
		if err := os.WriteFile(filepath.Join(dest, file), []byte(body), 0600); err != nil {
			os.RemoveAll(dest)
			return "", err
		}
	}
	return dest, nil
}
