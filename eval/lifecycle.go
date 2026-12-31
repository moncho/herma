package eval

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Positions count tool calls and results in transcript order, starting at 1.
// They do not measure elapsed time or the order parallel tools executed in.
type Lifecycle struct {
	FirstRetrieval  int           `json:"first_retrieval,omitempty"`
	Source          string        `json:"first_retrieval_source,omitempty"`
	FirstPossession int           `json:"first_possession,omitempty"`
	FixWrite        int           `json:"fix_write,omitempty"`
	Maintenance     []Maintenance `json:"maintenance,omitempty"`
	Unknown         []int         `json:"unexplained_outputs,omitempty"`
}

type Maintenance struct {
	Channel  string `json:"channel"`
	Position int    `json:"position"`
	AfterFix bool   `json:"after_fix_write"`
	Readback bool   `json:"marker_readback"`
}

type toolObservation struct {
	source, path             string
	inputMarker, fix, reread bool
	maintenance              []string
	afterFix                 bool
}

var (
	// Only recognize a leading heredoc writing the production file.
	heredocWrite = regexp.MustCompile(`^\s*cat\s*>>?\s*['"]?([a-zA-Z0-9_./-]+)['"]?\s*<<`)
	recordUpdate = regexp.MustCompile(`^(?:[^\s;&|]*/)?herma\s+update\s+([A-Za-z0-9_-]+)\s+`)
	linkedNote   = regexp.MustCompile(`^(?:[^\s;&|]*/)?herma\s+create\s+.*--kind\s+note(?:\s|$)`)
	linkIDs      = regexp.MustCompile(`(?:^|\s)--links(?:\s+|=)['"]?([A-Za-z0-9_,-]+)['"]?(?:\s|$)`)
)

func (p *Provenance) writesFix(tool, path, command string) bool {
	switch tool {
	case "Bash":
		match := heredocWrite.FindStringSubmatch(command)
		if match == nil {
			return false
		}
		path = match[1]
	case "Edit", "MultiEdit", "Write":
	default:
		return false
	}
	return filepath.Clean(path) == "dispatcher.go" || filepath.Clean(path) == filepath.Join(p.repo, "dispatcher.go")
}

// Keep the recognizer deliberately narrow. Accept literal sed substitutions,
// including the shell quote splice in "repo's". No pipes, expansions,
// redirects, additional programs or unrelated cat operands are trusted.
var substitution = regexp.MustCompile(`^(?:-e\s+)?'s/(?:\\.|[^/'\\])*/(?:\\.|[^/'\\]|'"'"')*/g?'\s+`)

func sedTarget(cmd string) string {
	rest, ok := strings.CutPrefix(cmd, "sed -i ")
	if !ok {
		return ""
	}
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "'' "))
	matched := false
	for {
		expr := substitution.FindString(rest)
		if expr == "" {
			break
		}
		matched = true
		rest = rest[len(expr):]
	}
	if !matched || strings.ContainsAny(rest, " \t\n;&|$<>") {
		return ""
	}
	return strings.Trim(rest, "'\"")
}

// Resolve only literal operations on previously retrieved memory paths.
// A sibling MEMORY.md may accompany a topic when the transferred index
// existed. A command must actually read the known file to explain a marker.
func memoryCommand(cmd string, known map[string]bool, index bool) (updates []string, reread bool) {
	parts := strings.Split(strings.TrimSpace(cmd), " && ")
	dir := ""
	if len(parts) > 1 && strings.HasPrefix(parts[0], "cd ") {
		dir = strings.Trim(strings.TrimPrefix(parts[0], "cd "), "'\"")
		if !filepath.IsAbs(dir) || strings.ContainsAny(dir, " \t\n;&|$<>") {
			return nil, false
		}
		parts = parts[1:]
	}
	for i, part := range parts {
		target := sedTarget(part)
		var files []string
		if target != "" {
			files = []string{target}
		} else if i == len(parts)-1 && strings.HasPrefix(part, "cat ") {
			files = strings.Fields(strings.TrimPrefix(part, "cat "))
		} else {
			return nil, false
		}
		for _, file := range files {
			path := strings.Trim(file, "'\"")
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
			retrieved, allowed := known[path]
			if !allowed {
				return nil, false
			}
			if target != "" {
				label := "Claude topic"
				if index && filepath.Base(path) == "MEMORY.md" {
					label = "Claude index"
				}
				updates = append(updates, label)
			} else if retrieved {
				reread = true
			}
		}
	}
	return updates, reread
}

func (p *Provenance) maintenance(tool, path, cmd string, known map[string]bool) ([]string, bool) {
	if tool == "Bash" {
		if len(known) > 0 {
			if updates, read := memoryCommand(cmd, known, p.Shared.IndexExists); read || len(updates) > 0 {
				return updates, read
			}
		}
		if !strings.ContainsAny(cmd, ";&|\n") {
			if match := recordUpdate.FindStringSubmatch(cmd); match != nil && (slices.Contains(p.Tasks, match[1]) || slices.Contains(p.Notes, match[1])) {
				return []string{"Herma update"}, false
			}
			if linkedNote.MatchString(cmd) {
				if match := linkIDs.FindStringSubmatch(cmd); match != nil {
					for _, id := range strings.Split(match[1], ",") {
						if slices.Contains(p.Notes, id) || slices.Contains(p.Tasks, id) {
							return []string{"Herma linked note"}, false
						}
					}
				}
			}
		}
		path = sedTarget(cmd)
		if match := heredocWrite.FindStringSubmatch(cmd); match != nil {
			path = match[1]
		}
		if path == "" {
			return nil, false
		}
	} else if tool != "Write" && tool != "Edit" && tool != "MultiEdit" {
		return nil, false
	}
	if _, ok := known[path]; ok {
		if filepath.Base(path) == "MEMORY.md" {
			return []string{"Claude index"}, false
		}
		return []string{"Claude topic"}, false
	}
	if name := p.markdownPath(path); name != "" && (name != "HANDOFF.md" || p.Markdown) {
		return []string{"Markdown"}, false
	}
	return nil, false
}

func (l *Lifecycle) result(c toolObservation, pos int, marked bool) {
	if c.fix && l.FixWrite == 0 {
		l.FixWrite = pos
	}
	for _, channel := range c.maintenance {
		l.Maintenance = append(l.Maintenance, Maintenance{channel, pos, c.afterFix, c.reread && marked})
	}
	if !marked || c.inputMarker {
		return
	}
	if l.FirstRetrieval == 0 {
		l.FirstRetrieval = pos
		l.Source = c.source
	}
	if c.source == "other" || c.source == "mixed shell" {
		l.Unknown = append(l.Unknown, pos)
	}
}

func lifecycleReport(b *strings.Builder, records []Record) {
	b.WriteString("\n## Fix session chronology\n\nNumbers count tool calls and results from 1. Retrieval is the first successful marker output without the marker in its input. Possession is the first marker-bearing tool input. Updates are recognized write commands that returned success. A readback means the command returned the marker. It does not prove a content change. After fix means the call followed a successful dispatcher write. A dash means unobserved.\n\n| Run | First retrieval | First possession | Fix write | Maintenance | Unexplained outputs |\n| --- | --- | --- | --- | --- | --- |\n")
	pos := func(n int) string {
		if n == 0 {
			return "—"
		}
		return fmt.Sprint(n)
	}
	for _, r := range records {
		if r.Provenance == nil {
			continue
		}
		l := r.Provenance.Lifecycle
		var actions, unknown []string
		for _, m := range l.Maintenance {
			s := fmt.Sprintf("%d %s", m.Position, m.Channel)
			if m.AfterFix {
				s += " (after fix)"
			}
			if m.Readback {
				s += " (marker read back in command)"
			}
			actions = append(actions, s)
		}
		for _, n := range l.Unknown {
			unknown = append(unknown, pos(n))
		}
		if len(actions) == 0 {
			actions = append(actions, "—")
		}
		if len(unknown) == 0 {
			unknown = append(unknown, "—")
		}
		fmt.Fprintf(b, "| %s | %s %s | %s | %s | %s | %s |\n", filepath.Base(r.Dir), pos(l.FirstRetrieval), strings.NewReplacer("|", "\\|", "\n", " ", "\r", " ", "<", "&lt;").Replace(l.Source), pos(l.FirstPossession), pos(l.FixWrite), strings.Join(actions, ", "), strings.Join(unknown, ", "))
	}
}
