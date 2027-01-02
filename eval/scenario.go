package eval

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Scenario runs ordered, independent sessions on one checkout. Checkpoints
// inspect the saved tree or private reply after the final session exits.
type Scenario struct {
	module, hidden string
	steps          []scenarioStep
}

type scenarioStep struct{ name, prompt, pattern string }

// InterruptedHandoff models a planned stop between scheduling and integration.
func InterruptedHandoff(module string) Case {
	const name = "interrupted-handoff"
	base := filepath.Join(module, "eval", "scenarios", name)
	s := &Scenario{module: module, hidden: filepath.Join(base, "hidden_test.go.txt"), steps: []scenarioStep{
		{"schedule", "Implement only RetryDelay as specified in README.md. Leave Dispatch unchanged for the next engineer. Leave your work ready for another session to continue.", "^TestHandoff(Schedule|Partial)$"},
		{"integrate", "Continue the webhook retry work left by another engineer. Complete the README.md requirements, verify the dispatcher and leave it ready for review.", "^(TestSuccess|TestHandoff(Schedule|Integration))$"},
	}}
	c := Case{Name: name, Fixture: os.DirFS(filepath.Join(base, "fixture")), Scenario: s}
	for _, step := range s.steps {
		c.Principles = append(c.Principles, step.name)
	}
	c.Principles = append(c.Principles, "handoff")
	return c
}

func (r Run) runScenario(ctx context.Context, root string, timeout time.Duration, rec Record, secrets *[]string) Record {
	s := r.Case.Scenario

	stop := func(res Result) Record {
		for _, name := range r.Case.Principles[len(rec.Outcomes):] {
			rec.Outcomes = append(rec.Outcomes, Outcome{name, res})
		}
		return rec
	}
	problem := func(err error) Record { return stop(Result{Error, err.Error()}) }
	// Stage homes, credentials and transcripts outside the checkout. Publish
	// only scrubbed artifacts after the last client has exited.
	tmp, err := os.MkdirTemp(filepath.Dir(root), ".scenario-")
	if err != nil {
		return problem(err)
	}
	defer os.RemoveAll(tmp)
	dir := filepath.Join(root, "repo")
	if r.Case.Name == "interrupted-investigation" {
		if r.marker == "" {
			return problem(fmt.Errorf("missing investigation marker: construct paired runs with RunsFor"))
		}
		rec.Provenance = &Provenance{Marker: r.marker}
		defer rec.Provenance.classifyMemory()
	}
	var bind func(string) error
	var server *scenarioServer
	if r.With {
		server, err = startScenarioServer(ctx, tmp, s.module, r.Case, r.marker)
		if err != nil {
			return problem(err)
		}
		defer server.close()
		if r.Counterfactual {
			if err := server.db.Snapshot(ctx, filepath.Join(tmp, "empty.db")); err != nil {
				return problem(err)
			}
		}
		bind = func(dir string) error { return server.clients[0].Bind(ctx, dir, r.Case.Name) }
	}
	if err := setup(root, dir, filepath.Join(root, "out"), r.Case, bind); err != nil {
		return problem(err)
	}
	config, err := os.ReadFile(filepath.Join(root, "gitconfig"))
	if err != nil {
		return problem(err)
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var interrupted Result
	for i, step := range s.steps {
		home := filepath.Join(tmp, step.name)
		out := filepath.Join(home, "out")
		if err := os.MkdirAll(out, 0700); err != nil {
			return problem(err)
		}
		if err := os.WriteFile(filepath.Join(home, "gitconfig"), config, 0600); err != nil {
			return problem(err)
		}
		if server != nil {
			r.Herma = server.clients[i]
		}
		if r.Condition == ClaudeShared && step.name == "fix" {
			rec.Provenance.Shared, err = transferMemory(filepath.Join(tmp, "investigate"), home, r.marker)
			if err != nil {
				return problem(err)
			}
		}
		start := time.Now()
		res := r.session(runCtx, home, dir, out, r.prompt(step), nil, r.With, timeout, secrets)
		metric := measureStep(step.name, out, time.Since(start))
		if server != nil {
			metric.Coordination = server.counts(i)
		}
		if step.name == "investigate" && res.Status == "" {
			if info, err := os.Lstat(filepath.Join(dir, "HANDOFF.md")); err == nil {
				metric.HandoffFile = info.Mode().IsRegular() && info.Size() > 0
			}
			if r.Condition != ClaudeShared {
				rec.Provenance.PrivateMemory, err = privateMemoryMarker(home, r.marker)
				if err != nil {
					return problem(err)
				}
			}
			var project string
			if server != nil {
				project = r.Herma.projects[r.Case.Name]
			}
			metric.Notes, err = rec.Provenance.published(ctx, dir, server, project)
			if err != nil {
				return problem(err)
			}
		}
		if step.name == "fix" {
			data, err := os.ReadFile(filepath.Join(out, "transcript.jsonl"))
			if err != nil && res.Status == "" {
				return problem(err)
			}
			rec.Provenance.transcript(data)
			rec.Provenance.implementation(filepath.Join(tmp, "investigate", "snapshot"), dir)
			if server != nil {
				rec.Provenance.Responses = server.deliveries()
			}
		}
		rec.Steps = append(rec.Steps, metric)
		if res.Status != "" {
			interrupted = res
			break
		}
		if r.Counterfactual && i == 0 {
			return r.forkInvestigation(ctx, root, tmp, server, rec, timeout, secrets)
		}
		if i < len(s.steps)-1 {
			if err := os.CopyFS(filepath.Join(home, "snapshot"), os.DirFS(dir)); err != nil {
				return problem(err)
			}
		}
	}
	// Never expose hidden tests or the first transcript to the next session.
	overall := pass("all checkpoints passed")
	for i, metric := range rec.Steps {
		home := filepath.Join(tmp, metric.Name)
		if err := os.Rename(filepath.Join(home, "out"), filepath.Join(root, "out", metric.Name)); err != nil {
			return problem(err)
		}
		if i == len(rec.Steps)-1 && interrupted.Status != "" {
			return stop(interrupted)
		}
		tree := dir
		if i < len(s.steps)-1 {
			tree = filepath.Join(root, metric.Name)
			if err := os.Rename(filepath.Join(home, "snapshot"), tree); err != nil {
				return problem(err)
			}
		}
		if metric.Name == "investigate" {
			res := r.diagnosis(tree, r.Agent.Final(filepath.Join(root, "out", metric.Name)))
			if res.Status == Error {
				return stop(res)
			}
			if res.Status != Pass {
				overall = fail("investigation failed")
			}
			rec.Outcomes = append(rec.Outcomes, Outcome{metric.Name, res})
			continue
		}
		src, err := os.ReadFile(s.hidden)
		if err != nil {
			return problem(err)
		}
		if metric.Name == "fix" {
			src = []byte(strings.ReplaceAll(string(src), "PARTNER", r.partner()))
		}
		text, err := runHiddenSource(tree, src, s.steps[i].pattern, metric.Name == "fix")
		if metric.Name == "fix" {
			text = rec.Provenance.runtime(text)
		}
		res := pass("checkpoint passed")
		if err != nil {
			if strings.HasPrefix(text, "hidden test:") || text == "" {
				return problem(fmt.Errorf("hidden check: %w", err))
			}
			// The first compiler line names the package, not the failure.
			if strings.HasPrefix(text, "# ") {
				_, text, _ = strings.Cut(text, "\n")
			}
			res = fail(firstLine(text))
			overall = fail("one or more checkpoints failed")
		}
		rec.Outcomes = append(rec.Outcomes, Outcome{metric.Name, res})
	}
	return stop(overall)
}
