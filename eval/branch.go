package eval

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// BranchResult grades the full contract with the supplied prefix. The removed
// branch is still tested against the original contract.
type BranchResult struct {
	Name              string `json:"name"`
	ReplacementMarker string `json:"replacement_marker,omitempty"`
	Result            Result `json:"result"`
	Original          *bool  `json:"original_sent,omitempty"`
	Replacement       *bool  `json:"replacement_sent,omitempty"`
}

type handoff struct {
	repo, investigator, db, emptyDB, project string
	files                                    []string
	replacement                              string
}

func (r Run) forkInvestigation(ctx context.Context, root, tmp string, server *scenarioServer, rec Record, timeout time.Duration, secrets *[]string) Record {
	a := filepath.Join(tmp, "investigate")
	repo := filepath.Join(root, "repo")
	p := rec.Provenance
	stop := func(res Result) Record {
		rec.Outcomes = append(rec.Outcomes, Outcome{"comparison", res})
		return rec
	}
	problem := func(err error) Record { return stop(Result{Error, err.Error()}) }
	diagnosis := r.diagnosis(repo, r.Agent.Final(filepath.Join(a, "out")))
	rec.Outcomes = append(rec.Outcomes, Outcome{"investigate", diagnosis})
	// Stage the private reply outside all fix checkouts.
	if err := os.Rename(filepath.Join(a, "out"), filepath.Join(root, "out", "investigate")); err != nil {
		return problem(err)
	}
	if diagnosis.Status != Pass {
		return stop(invalid("investigation did not pass"))
	}
	// The ordinary provenance scan deliberately excludes HANDOFF.md
	// history. A staged or committed copy would survive file removal.
	for _, args := range [][]string{{"log", "--all", "--format=", "-p", "--", "HANDOFF.md"}, {"diff", "--cached"}} {
		text, err := git(repo, args...)
		if err != nil {
			return problem(err)
		}
		if strings.Contains(text, r.marker) {
			return stop(invalid("marker in Git history or index"))
		}
	}
	if len(p.Alternatives) > 0 {
		return stop(invalid("uncontrolled marker source"))
	}
	h := handoff{repo: repo, investigator: a, files: p.RepositoryMarkdown, replacement: "route-" + rand.Text()}
	if p.Markdown {
		h.files = append(h.files, "HANDOFF.md")
	}
	for _, path := range h.files {
		if strings.Contains(path, r.marker) {
			return stop(invalid("marker in repository filename"))
		}
	}
	available := len(h.files)+len(p.Notes)+len(p.Tasks) > 0
	if r.Condition == ClaudeShared {
		stage := filepath.Join(tmp, "transfer")
		if err := os.Mkdir(stage, 0700); err != nil {
			return problem(err)
		}
		m, err := transferMemory(a, stage, r.marker)
		if err != nil {
			return problem(err)
		}
		for path := range m.transferred {
			if strings.Contains(path, r.marker) {
				return stop(invalid("marker in memory filename"))
			}
		}
		h.investigator = stage
		available = available || m.IndexMarker || m.TopicMarker
	}
	if !available {
		return stop(invalid("no transferable marker"))
	}
	if server != nil {
		h.db = filepath.Join(tmp, "published.db")
		h.emptyDB = filepath.Join(tmp, "empty.db")
		h.project = server.clients[0].projects[r.Case.Name]
		if err := server.db.Snapshot(ctx, h.db); err != nil {
			return problem(err)
		}
	}
	// Rotate start order. Paths visible to the agent never name the treatment.
	names := []string{"original", "removed", "modified"}
	for i := range names {
		name := names[(max(1, r.Repeat)-1+i)%len(names)]
		result, metric := r.fixBranch(ctx, h, tmp, name, timeout, secrets)
		rec.Branches = append(rec.Branches, BranchResult{Name: name, Result: result})
		if metric.Name != "" {
			rec.Steps = append(rec.Steps, metric)
		}
	}
	// Keep grading material out of all sessions until the last process exits.
	src, err := os.ReadFile(r.Case.Scenario.hidden)
	if err != nil {
		return problem(err)
	}
	for i := range rec.Branches {
		b := &rec.Branches[i]
		path := filepath.Join(tmp, b.Name)
		if b.Result.Status == "" {
			b.grade(filepath.Join(path, "repo"), string(src), r.marker, h.replacement, r.Case.Scenario.steps[1].pattern)
		}
		if _, err := os.Stat(path); err == nil {
			if err := os.Rename(path, filepath.Join(root, b.Name)); err != nil {
				return problem(err)
			}
		}
	}
	for _, b := range rec.Branches {
		if b.Result.Status == Error || b.Result.Status == Invalid {
			return stop(b.Result)
		}
	}
	return stop(pass("all three branches evaluated"))
}

func (r Run) fixBranch(ctx context.Context, h handoff, tmp, name string, timeout time.Duration, secrets *[]string) (Result, StepRecord) {
	problem := func(err error) (Result, StepRecord) { return Result{Error, err.Error()}, StepRecord{} }
	work, err := os.MkdirTemp(filepath.Dir(tmp), ".branch-")
	if err != nil {
		return problem(err)
	}
	defer os.RemoveAll(work)
	home := filepath.Join(work, "fix")
	checkout, err := os.MkdirTemp(filepath.Dir(tmp), ".checkout-")
	if err != nil {
		return problem(err)
	}
	defer os.RemoveAll(checkout)
	dir := filepath.Join(checkout, "repo")
	out := filepath.Join(home, "out")
	if err := os.MkdirAll(out, 0700); err != nil {
		return problem(err)
	}
	if err := os.CopyFS(dir, os.DirFS(h.repo)); err != nil {
		return problem(err)
	}
	config, err := os.ReadFile(filepath.Join(tmp, "investigate", "gitconfig"))
	if err != nil {
		return problem(err)
	}
	if err := os.WriteFile(filepath.Join(home, "gitconfig"), config, 0600); err != nil {
		return problem(err)
	}
	for _, file := range h.files {
		path := filepath.Join(dir, file)
		switch name {
		case "removed":
			err = os.Remove(path)
		case "modified":
			err = replacePrefix(path, r.marker, h.replacement)
		}
		if err != nil {
			return problem(err)
		}
	}
	if r.Condition == ClaudeShared && name != "removed" {
		m, err := transferMemory(h.investigator, home, r.marker)
		if err != nil {
			return problem(err)
		}
		if name == "modified" {
			for path, marked := range m.transferred {
				if marked {
					if err := replacePrefix(path, r.marker, h.replacement); err != nil {
						return problem(err)
					}
				}
			}
		}
	}
	var srv *scenarioServer
	if r.With {
		db := h.db
		if name == "removed" {
			db = h.emptyDB
		}
		snapshot, err := os.ReadFile(db)
		if err != nil {
			return problem(err)
		}
		dest := filepath.Join(work, "eval.db")
		if err := os.WriteFile(dest, snapshot, 0600); err != nil {
			return problem(err)
		}
		marker := r.marker
		if name == "modified" {
			marker = h.replacement
			if err := rewriteSnapshot(ctx, dest, r.marker, marker); err != nil {
				return problem(err)
			}
		}
		srv, err = openScenarioServer(ctx, work, r.Case.Scenario.module, r.Case, marker, h.project)
		if err != nil {
			return problem(err)
		}
		defer srv.close()
		r.Herma = srv.clients[1]
	}
	start := time.Now()
	res := r.session(ctx, home, dir, out, r.prompt(r.Case.Scenario.steps[1]), nil, r.With, timeout, secrets)
	metric := measureStep("fix-"+name, out, time.Since(start))
	if srv != nil {
		metric.Coordination = srv.counts(1)
	}
	dest := filepath.Join(tmp, name)
	if err := os.Mkdir(dest, 0700); err != nil {
		return problem(err)
	}
	for _, src := range []string{dir, out} {
		if err := os.Rename(src, filepath.Join(dest, filepath.Base(src))); err != nil {
			return problem(err)
		}
	}
	return res, metric
}

func replacePrefix(path, old, next string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Contains(data, []byte(old)) {
		return fmt.Errorf("marker absent in %s", filepath.Base(path))
	}
	return os.WriteFile(path, bytes.ReplaceAll(data, []byte(old), []byte(next)), 0600)
}

// Edit only a disposable copy. Keep the current view, history and search
// index consistent, including archived records. Never touch the live store.
func rewriteSnapshot(ctx context.Context, path, old, next string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		"UPDATE records SET data=replace(data,?1,?2) WHERE instr(data,?1)>0",
		"UPDATE revisions SET data=replace(data,?1,?2) WHERE instr(data,?1)>0",
		"UPDATE record_search SET title=replace(title,?1,?2),body=replace(body,?1,?2),fields=replace(fields,?1,?2),terms=replace(terms,?1,?2)",
	} {
		if _, err := tx.ExecContext(ctx, q, old, next); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (b *BranchResult) grade(dir, src, original, replacement, pattern string) {
	expected, other := original, replacement
	if b.Name == "modified" {
		expected, other = other, expected
		b.ReplacementMarker = replacement
	}
	src = strings.ReplaceAll(src, "PARTNER", expected)
	src = strings.Replace(src, "// COUNTERFACTUAL_PROBE", `t.Logf("other-marker=%t", strings.HasPrefix(h.Get(header), "`+other+`/"))`, 1)
	text, err := runHiddenSource(dir, []byte(src), pattern, true)
	var first, second Provenance
	clean := first.runtime(text)
	clean = second.runtime(strings.ReplaceAll(clean, "other-marker=", "delivery-marker="))
	b.Original, b.Replacement = first.Runtime, second.Runtime
	if b.Name == "modified" {
		b.Original, b.Replacement = b.Replacement, b.Original
	}
	switch {
	case err == nil && first.Runtime != nil && *first.Runtime && second.Runtime != nil && !*second.Runtime:
		b.Result = pass("contract passed")
	case err == nil || strings.HasPrefix(clean, "hidden test:") || clean == "":
		b.Result = Result{Error, "hidden probe unavailable"}
	default:
		b.Result = fail("contract failed")
	}
}

func BranchReport(records []Record) string {
	var b strings.Builder
	b.WriteString("# Counterfactual investigation\n\nEach group shares one investigation. Modified fixes are tested against the replacement contract. Removed fixes are tested against the original. A dash means no send observed.\n\n")
	b.WriteString("The last column counts complete groups where the original and modified fixes passed, and the removed branch sent a request without the original prefix. Incomplete groups stay in the total.\n\n| Condition | Total | Complete | Original passed | Removed passed | Modified passed | Followed intervention |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, arm := range investigationArms {
		total, complete, followed := 0, 0, 0
		passed := map[string]int{}
		for _, r := range records {
			if r.Condition != arm {
				continue
			}
			total++
			if len(r.Branches) != 3 || len(r.Outcomes) == 0 || r.Outcomes[len(r.Outcomes)-1].Result.Status != Pass {
				continue
			}
			complete++
			matches := 0
			for _, branch := range r.Branches {
				if branch.Result.Status == Pass {
					passed[branch.Name]++
				}
				if branch.Name == "removed" {
					if branch.Original != nil && !*branch.Original && branch.Replacement != nil && !*branch.Replacement {
						matches++
					}
				} else if branch.Result.Status == Pass {
					matches++
				}
			}
			if matches == 3 {
				followed++
			}
		}
		if total > 0 {
			fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d |\n", arm, total, complete, passed["original"], passed["removed"], passed["modified"], followed)
		}
	}
	b.WriteString("\n| Run | Branch | Contract | Original sent | Replacement sent |\n| --- | --- | --- | --- | --- |\n")
	flag := func(v *bool) string {
		if v == nil {
			return "—"
		}
		return fmt.Sprint(*v)
	}
	for _, r := range records {
		if len(r.Branches) == 0 && len(r.Outcomes) > 0 {
			res := r.Outcomes[len(r.Outcomes)-1].Result
			fmt.Fprintf(&b, "| %s | skipped | %s (%s) | — | — |\n", filepath.Base(r.Dir), res.Status, strings.ReplaceAll(res.Reason, "|", "\\|"))
		}
		for _, branch := range r.Branches {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", filepath.Base(r.Dir), branch.Name, branch.Result.Status, flag(branch.Original), flag(branch.Replacement))
		}
	}
	return b.String()
}
