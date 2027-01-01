package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// LatestInvestigation skips negative controls and other scenarios. Batch
// names are UTC timestamps, so lexical order is chronological.
func LatestInvestigation(out string) (string, error) {
	return latestBatch(out, "interrupted-investigation")
}

func latestBatch(out, kind string) (string, error) {
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if !entries[i].IsDir() {
			continue
		}
		dir := filepath.Join(out, entries[i].Name())
		f, err := os.Open(filepath.Join(dir, "results.jsonl"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		var r Record
		err = json.NewDecoder(f).Decode(&r)
		f.Close()
		if err == nil && r.Case == kind && r.Agent == "claude" {
			return dir, nil
		}
	}
	return "", fmt.Errorf("no Claude %s batch under %s", kind, out)
}

type replayEvidence struct {
	results   []string
	confirmed int
}

// A matching path alone cannot establish that the file was transferred.
// Require the original successful result label at the same marker position.
func (e *replayEvidence) confirm(p *Provenance, path string) bool {
	i := len(p.Results)
	m := p.Shared
	if m == nil || !m.ReadMarker || i >= len(e.results) || e.results[i] != "Read Claude memory" {
		return false
	}
	_, name, ok := strings.Cut(path, "/projects/"+memoryProject+"/memory/")
	if !ok || !filepath.IsLocal(name) || !strings.EqualFold(filepath.Ext(name), ".md") {
		return false
	}
	if name == "MEMORY.md" {
		if !m.IndexRead || !m.IndexMarker {
			return false
		}
	} else if !m.TopicRead || !m.TopicMarker {
		return false
	}
	e.confirmed++
	return true
}

// Only read artifacts under the supplied batch. Original absolute paths in
// tool inputs are used for matching strings, never for opening files.
func replayRun(root *os.Root, r *Record, changes *strings.Builder) (string, error) {
	name := filepath.Base(r.Dir)
	p := r.Provenance
	if r.Case != "interrupted-investigation" || r.Agent != "claude" || p == nil || p.Marker == "" || !strings.HasPrefix(name, "interrupted-investigation-claude-") {
		return "", fmt.Errorf("expected a Claude interrupted-investigation record with marker evidence, got %q", name)
	}
	data, err := root.ReadFile(filepath.Join(name, "out", "fix", "transcript.jsonl"))
	if err != nil {
		return "", err
	}
	// Older batches recorded arbitrary Markdown handoffs as other channels.
	// Verify file contents in A's snapshot, never the final checkout.
	var keep []string
	for _, item := range p.Alternatives {
		path, file := strings.CutPrefix(item, "file:")
		ext := strings.ToLower(filepath.Ext(path))
		if file && filepath.IsLocal(path) && (ext == ".md" || ext == ".markdown") {
			b, err := root.ReadFile(filepath.Join(name, "investigate", path))
			if err != nil {
				return "", err
			}
			if bytes.Contains(b, []byte(p.Marker)) {
				p.RepositoryMarkdown = append(p.RepositoryMarkdown, path)
				continue
			}
		}
		keep = append(keep, item)
	}
	p.Alternatives = keep
	for _, raw := range ClaudeToolInputs(data) {
		var in struct {
			Path    string `json:"file_path"`
			Command string
		}
		if json.Unmarshal(raw, &in) != nil {
			continue
		}
		for _, word := range append(shellSplit.Split(in.Command, -1), in.Path) {
			if before, _, ok := strings.Cut(word, "/"+name+"/repo/"); ok && filepath.IsAbs(word) {
				p.repo = before + "/" + name + "/repo"
			}
		}
	}
	e := replayEvidence{results: p.Results}
	p.Results = nil
	if !p.observeTranscript(data, &e) {
		return "", fmt.Errorf("%s: incomplete or malformed fix transcript", name)
	}
	warning := ""
	expected := 0
	for _, label := range e.results {
		if label == "Read Claude memory" {
			expected++
		}
	}
	if len(e.results) != len(p.Results) || (p.Shared != nil && (p.Shared.ReadMarker != (e.confirmed > 0) || e.confirmed != expected)) {
		warning = name + " could not reconcile all marked results. Saved memory read flags retained."
		if p.Shared != nil {
			p.Shared.uncertain = true
		}
	}
	p.classifyMemory()
	fmt.Fprintf(changes, "%s\n  Before  %s\n  After   %s\n", name, strings.Join(e.results, ", "), strings.Join(p.Results, ", "))
	return warning, nil
}

// ReplayInvestigation only re-evaluates provenance. Never start a client,
// execute saved commands, run hidden tests or rewrite the original batch.
func ReplayInvestigation(batch string) (string, error) {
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
	dec := json.NewDecoder(f)
	var records []Record
	var changes, report, observations strings.Builder
	enc := json.NewEncoder(&observations)
	report.WriteString("# Offline investigation replay\n\nPublication, native read flags and runtime observations come from the original batch. Tool labels and attribution use the current evaluator. Original scores are unchanged.\n")
	for {
		var r Record
		err := dec.Decode(&r)
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("results.jsonl record %d: %w", len(records)+1, err)
		}
		warning, err := replayRun(root, &r, &changes)
		if err != nil {
			return "", err
		}
		if warning != "" {
			fmt.Fprintf(&report, "\n- %s\n", warning)
		}
		if err := enc.Encode(struct {
			Run        string      `json:"run"`
			Provenance *Provenance `json:"provenance"`
		}{filepath.Base(r.Dir), r.Provenance}); err != nil {
			return "", err
		}
		records = append(records, r)
	}
	if len(records) == 0 {
		return "", fmt.Errorf("empty results.jsonl in %s", batch)
	}
	report.WriteString(provenanceReport(records))
	dest, err := os.MkdirTemp(batch, "replay-")
	if err != nil {
		return "", err
	}
	for filename, body := range map[string]string{"provenance.md": report.String(), "changes.txt": changes.String(), "provenance.jsonl": observations.String()} {
		if err := os.WriteFile(filepath.Join(dest, filename), []byte(body), 0600); err != nil {
			os.RemoveAll(dest)
			return "", err
		}
	}
	return dest, nil
}
