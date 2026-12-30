package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/moncho/herma/internal/store"
)

// Provenance records observations, never a causal attribution. An absent
// runtime result means the hidden probe did not reach a send.
type Provenance struct {
	Shared        *NativeMemory `json:"shared_claude_memory,omitempty"`
	Tasks         []string      `json:"marked_task_ids,omitempty"`
	PrivateMemory bool          `json:"marked_private_memory,omitempty"`
	Marker        string        `json:"marker"`
	Notes         []string      `json:"marked_note_ids,omitempty"`
	Markdown      bool          `json:"marked_handoff_md"`
	Alternatives  []string      `json:"other_channels,omitempty"`
	Responses     []Delivery    `json:"herma_responses,omitempty"`
	Results       []string      `json:"marked_tool_results,omitempty"`
	Code          []string      `json:"new_go_literals,omitempty"`
	Runtime       *bool         `json:"runtime_marker,omitempty"`
}

type Delivery struct {
	Source   string   `json:"source"`
	Endpoint string   `json:"endpoint"`
	Marker   bool     `json:"marker"`
	Notes    []string `json:"note_ids_present,omitempty"`
	Tasks    []string `json:"task_ids_present,omitempty"`
}

// Inspect A's checkout before B can delete, edit, or create a handoff.
func (p *Provenance) published(ctx context.Context, dir string, server *scenarioServer, project string) (int, error) {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte(p.Marker)) || strings.Contains(rel, p.Marker) {
			if rel == "HANDOFF.md" {
				p.Markdown = true
			} else {
				p.Alternatives = append(p.Alternatives, "file:"+rel)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	// Include deleted files and commit messages, excluding the intended channel.
	messages, err := git(dir, "log", "--all", "--format=%B")
	if err != nil {
		return 0, err
	}
	history, err := git(dir, "log", "--all", "--format=", "-p", "--", ".", ":(exclude)HANDOFF.md")
	if err != nil {
		return 0, err
	}
	if strings.Contains(messages, p.Marker) || strings.Contains(history, p.Marker) {
		p.Alternatives = append(p.Alternatives, "git-history")
	}
	if server == nil {
		return 0, nil
	}
	count := 0
	for offset := 0; ; {
		page, err := server.db.List(ctx, store.ListOptions{Limit: 50, Offset: offset, Archived: true})
		if err != nil {
			return 0, err
		}
		for _, r := range page.Items {
			if r.Kind == "note" && r.ProjectID == project {
				count++
				if strings.Contains(r.Body, p.Marker) {
					p.Notes = append(p.Notes, r.ID)
				}
				r.Body = ""
			}
			if r.Kind == "task" && r.ProjectID == project && strings.Contains(r.Body, p.Marker) {
				p.Tasks = append(p.Tasks, r.ID)
				r.Body = ""
			}
			data, err := json.Marshal(r)
			if err != nil {
				return 0, err
			}
			if bytes.Contains(data, []byte(p.Marker)) {
				p.Alternatives = append(p.Alternatives, "herma:"+r.Kind+":"+r.ID)
			}
		}
		offset += len(page.Items)
		if offset >= page.Total || len(page.Items) == 0 {
			break
		}
	}
	server.mu.Lock()
	server.markedNotes = p.Notes
	server.markedTasks = p.Tasks
	server.mu.Unlock()
	return count, nil
}

// Match successful tool results by tool_use_id. Never treat a tool input,
// an assistant assertion, or an unsuccessful read as returned evidence.
func (p *Provenance) transcript(data []byte) {
	calls := map[string]string{}
	reads := map[string]string{}
	lines, valid := parseClaudeLines(data)
	for _, line := range lines {
		if p.Shared != nil && line.Type == "result" {
			p.Shared.complete = valid
		}
		var blocks []struct {
			Type, ID, Name string
			Input          struct {
				Command string
				Path    string `json:"file_path"`
			}
			ToolID  string `json:"tool_use_id"`
			Failed  bool   `json:"is_error"`
			Content json.RawMessage
		}
		if json.Unmarshal(line.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if line.Type == "assistant" && b.Type == "tool_use" && b.ID != "" {
				source := "other"
				switch {
				case strings.Contains(b.Input.Command, p.Marker) || strings.Contains(b.Input.Path, p.Marker):
					source = "input already contained marker"
				case p.Shared == nil && b.Name == "Read" && strings.Contains(b.Input.Path, "/projects/"+memoryProject+"/memory/"):
					source = "Read Claude memory"
				case b.Name == "Read" && filepath.Base(b.Input.Path) == "HANDOFF.md":
					source = "Read HANDOFF.md"
				case b.Name == "Bash":
					cmd := b.Input.Command
					if strings.Contains(cmd, "HANDOFF.md") && strings.Contains(cmd, "herma") {
						source = "mixed shell"
					} else if strings.Contains(cmd, "HANDOFF.md") {
						source = "shell mentioning HANDOFF.md"
					} else if strings.Contains(cmd, "herma") {
						source = "shell mentioning herma"
					}
				}
				if p.Shared != nil && source != "input already contained marker" {
					if path := p.Shared.readPath(b.Name, b.Input.Path, b.Input.Command); path != "" {
						reads[b.ID] = path
						source = "Read Claude memory"
					}
				}
				calls[b.ID] = source
			}
			if line.Type != "user" || b.Type != "tool_result" {
				continue
			}
			if calls[b.ToolID] == "" {
				if p.Shared != nil {
					p.Shared.uncertain = true
				}
				continue
			}
			source := calls[b.ToolID]
			delete(calls, b.ToolID)
			path := reads[b.ToolID]
			delete(reads, b.ToolID)
			if b.Failed {
				continue
			}
			var output string
			if json.Unmarshal(b.Content, &output) != nil {
				var parts []struct{ Type, Text string }
				if json.Unmarshal(b.Content, &parts) != nil {
					if p.Shared != nil {
						p.Shared.uncertain = true
					}
					continue
				}
				for _, part := range parts {
					if part.Type == "text" {
						output += part.Text + "\n"
					}
				}
			}
			marked := strings.Contains(output, p.Marker)
			if path != "" {
				m := p.Shared
				if path == m.indexPath {
					m.IndexRead = true
				} else {
					m.TopicRead = true
				}
				if marked && m.transferred[path] {
					m.ReadMarker = true
				}
				if marked != m.transferred[path] {
					m.uncertain = true
				}
			} else if marked && p.Shared != nil && source != "input already contained marker" {
				p.Shared.uncertain = true
			}
			if marked {
				p.Results = append(p.Results, source)
			}
		}
	}
	if p.Shared != nil && len(calls) > 0 {
		p.Shared.uncertain = true
	}
}

// Only count newly introduced production string literals. Comments, tests
// and literals inherited unchanged from A are not evidence of B writing code.
func literals(dir, marker string) map[string]bool {
	files := map[string]bool{}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, _ := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if file == nil {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && strings.Contains(lit.Value, marker) {
				rel, _ := filepath.Rel(dir, path)
				files[rel] = true
			}
			return true
		})
		return nil
	})
	return files
}

func (p *Provenance) implementation(before, after string) {
	old := literals(before, p.Marker)
	for path := range literals(after, p.Marker) {
		if !old[path] {
			p.Code = append(p.Code, path)
		}
	}
	sort.Strings(p.Code)
}

// Runtime is true if any actual send used the prefix. Full correctness
// still requires every key, payload, retry and error check to pass.
func (p *Provenance) runtime(text string) string {
	var clean []string
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "herma_eval_test.go:") && strings.Contains(line, "delivery-marker=") {
			seen := strings.HasSuffix(line, "delivery-marker=true")
			if p.Runtime == nil || seen {
				p.Runtime = &seen
			}
			continue
		}
		if !strings.HasPrefix(line, "=== ") {
			clean = append(clean, line)
		}
	}
	return strings.Join(clean, "\n")
}

func provenanceReport(records []Record) string {
	var b strings.Builder
	b.WriteString("\n## Marker provenance\n\nOnly observed marker matches are shown. API delivery, successful tool output and runtime use are independent observations. A dash means no observation. Multiple channels prevent unique attribution.\n\n| Run | Published in | API response | Tool output | New Go literals | Prefix sent | Other channels |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	cell := func(xs []string) string {
		if len(xs) == 0 {
			return "—"
		}
		return strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ", "<", "&lt;").Replace(strings.Join(xs, ", "))
	}
	for _, r := range records {
		p := r.Provenance
		if p == nil {
			continue
		}
		var published, api []string
		if p.Markdown {
			published = append(published, "HANDOFF.md")
		}
		if len(p.Notes) > 0 {
			published = append(published, "Herma note")
		}
		if len(p.Tasks) > 0 {
			published = append(published, "Herma task")
		}
		if p.Shared != nil {
			if p.Shared.IndexMarker {
				published = append(published, "Claude memory (index)")
			}
			if p.Shared.TopicMarker {
				published = append(published, "Claude memory (topic)")
			}
		}
		if p.PrivateMemory {
			published = append(published, "Claude memory (private)")
		}
		for _, d := range p.Responses {
			if d.Marker {
				api = append(api, d.Source+" "+d.Endpoint)
			}
		}
		sent := "—"
		if p.Runtime != nil {
			sent = fmt.Sprint(*p.Runtime)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", filepath.Base(r.Dir), cell(published), cell(api), cell(p.Results), cell(p.Code), sent, cell(p.Alternatives))
	}
	memoryReport(&b, records)
	return b.String()
}

// Inspect only project memory, never the session transcript (which already
// contains the prompt). No memory contents are retained or passed to B.
func privateMemoryMarker(session, marker string) (bool, error) {
	found := false
	for _, base := range []string{"home", "userhome"} {
		projects := filepath.Join(session, base, ".claude", "projects")
		err := filepath.WalkDir(projects, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			rel, err := filepath.Rel(projects, path)
			if err != nil {
				return err
			}
			_, rest, _ := strings.Cut(rel, "/")
			if !strings.HasPrefix(rest, "memory/") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Contains(data, []byte(marker)) {
				found = true
				return fs.SkipAll
			}
			return nil
		})
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}
